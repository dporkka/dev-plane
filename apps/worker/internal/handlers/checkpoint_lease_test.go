package handlers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/execution"
	"github.com/ai-dev-control-plane/execution/buildrecipe"
	"github.com/lib/pq"
	"github.com/pressly/goose/v3"
)

type workerCheckpointFixtureCustody struct {
	runID string
	data  []byte
	reads *int
}

func (c workerCheckpointFixtureCustody) OpenCheckpointArtifact(_ context.Context, run, provider, ref string) (io.ReadCloser, error) {
	(*c.reads)++
	if run != c.runID || provider != "fixture" || ref != "artifact" {
		return nil, errors.New("unexpected custody scope")
	}
	return io.NopCloser(bytes.NewReader(c.data)), nil
}

func TestWorkerCheckpointLeaseFence(t *testing.T) {
	db := newRunLeaseTestDB(t)
	checkWorkerCheckpointLease(t, db, "queued", false)
}
func checkWorkerCheckpointLease(t *testing.T, db *sql.DB, runID string, migrated bool) {
	t.Helper()
	ctx := context.Background()
	m := NewRunLeaseManager(db, nil)
	if !migrated {
		if _, err := db.Exec(`CREATE TABLE worker_checkpoint_evidence(effect_id TEXT PRIMARY KEY,run_id TEXT NOT NULL,lease_sha256 TEXT NOT NULL,receipt_payload TEXT NOT NULL,signature_hex TEXT NOT NULL,issuer_key_sha256 TEXT NOT NULL,created_at TEXT NOT NULL)`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`CREATE TABLE fixture_issuer(active INTEGER NOT NULL); INSERT INTO fixture_issuer VALUES(1)`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := m.Acquire(ctx, runID, "fixture-owner", now, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE agent_runs SET status='running' WHERE id=$1", runID); err != nil {
		t.Fatal(err)
	}
	pin := strings.Repeat("a", 64)
	recipe := buildrecipe.Recipe{Version: 1, Name: "demo", Source: pin, Toolchain: pin, Dependencies: pin, Policy: pin, Target: "linux-amd64-glibc", Style: "go", Packages: []buildrecipe.Package{{Name: "app", Requires: []string{}}}}
	rid, err := recipe.Digest()
	if err != nil {
		t.Fatal(err)
	}
	a := execution.Activation{RunID: runID, ID: "admitted-activation", Epoch: 3}
	data := []byte("worker artifact")
	sum := sha256.Sum256(data)
	c := buildrecipe.Checkpoint{RecipeDigest: rid, Phase: "build", Package: "app", InputDigest: pin, OutputDigest: hex.EncodeToString(sum[:])}
	intent, err := buildrecipe.NewCheckpointIntent(recipe, "build", "app", pin, a, 1)
	if err != nil {
		t.Fatal(err)
	}
	effect, err := execution.NewEffectReceipt(intent, "fixture", "artifact", data)
	if err != nil {
		t.Fatal(err)
	}
	receipt := buildrecipe.CheckpointReceipt{Checkpoint: c, Intent: intent, Effect: effect, ArtifactBytes: int64(len(data))}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := receipt.SigningBytes()
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, msg)
	reads := 0
	tokenHash := sha256.Sum256([]byte("fixture-owner"))
	trust := func(ctx context.Context, tx *sql.Tx, s workerCheckpointScope) (workerCheckpointTrust, error) {
		var active int
		if err := tx.QueryRowContext(ctx, "SELECT active FROM fixture_issuer").Scan(&active); err != nil {
			return workerCheckpointTrust{}, err
		}
		if active != 1 || s.RunID != runID || s.LeaseSHA256 != hex.EncodeToString(tokenHash[:]) || s.EffectID != string(intent.ID) {
			return workerCheckpointTrust{}, ErrRunLeaseUnavailable
		}
		return workerCheckpointTrust{Recipe: recipe, Activation: a, Intent: intent, Policy: buildrecipe.ReceiptIssuerPolicy{Provider: "fixture", Key: pub, MaxArtifactBytes: 1024}, Custody: workerCheckpointFixtureCustody{runID, data, &reads}}, nil
	}
	if _, err := m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, nil); err == nil {
		t.Fatal("missing authority")
	}
	if _, err := m.recordWorkerCheckpoint(ctx, runID, "foreign", receipt, sig, trust); err == nil {
		t.Fatal("foreign token")
	}
	if _, err := m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, make([]byte, 64), trust); err == nil || reads != 0 {
		t.Fatal("bad signature accessed custody")
	}
	if migrated {
		// Real PostgreSQL row-lock contention. A lease that was active
		// before the wait must be rejected before opening custody.
		db.SetMaxOpenConns(4)
		if _, err := db.Exec("UPDATE agent_runs SET execution_lease_expires_at=clock_timestamp()+interval '1.5 seconds' WHERE id=$1", runID); err != nil {
			t.Fatal(err)
		}
		blocker, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = blocker.Rollback() }()
		var locked string
		if err = blocker.QueryRowContext(ctx, "SELECT id FROM agent_runs WHERE id=$1 FOR UPDATE", runID).Scan(&locked); err != nil {
			t.Fatal(err)
		}
		result := make(chan error, 1)
		started := make(chan struct{})
		go func() {
			close(started)
			_, e := m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, trust)
			result <- e
		}()
		<-started
		if _, err = blocker.ExecContext(ctx, "SELECT pg_sleep(1.8)"); err != nil {
			t.Fatal(err)
		}
		if err = blocker.Commit(); err != nil {
			t.Fatal(err)
		}
		if err = <-result; !errors.Is(err, ErrRunLeaseUnavailable) || reads != 0 {
			t.Fatalf("row-lock expiry not denied before custody: reads=%d error=%v", reads, err)
		}
	}
	// A fixture deadline expires during actual custody verification. The
	// resolver is read-only and the eventual insert must not commit.
	if _, err := db.Exec("UPDATE agent_runs SET execution_lease_expires_at=$1 WHERE id=$2", time.Now().UTC().Add(1500*time.Millisecond), runID); err != nil {
		t.Fatal(err)
	}
	slowTrust := func(ctx context.Context, tx *sql.Tx, s workerCheckpointScope) (workerCheckpointTrust, error) {
		result, err := trust(ctx, tx, s)
		if err != nil {
			return result, err
		}
		select {
		case <-ctx.Done():
			return workerCheckpointTrust{}, ctx.Err()
		case <-time.After(1800 * time.Millisecond):
		}
		return result, nil
	}
	if _, err := m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, slowTrust); !errors.Is(err, ErrRunLeaseUnavailable) || reads != 1 {
		t.Fatalf("deadline during custody not denied after verification: reads=%d error=%v", reads, err)
	}
	var expiredCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM worker_checkpoint_evidence").Scan(&expiredCount); err != nil || expiredCount != 0 {
		t.Fatalf("expired evidence persisted: %d %v", expiredCount, err)
	}
	// Reset only this disposable fixture for the remaining successful/replay checks.
	if _, err := db.Exec("UPDATE agent_runs SET execution_lease_expires_at=$1 WHERE id=$2", time.Now().UTC().Add(time.Minute), runID); err != nil {
		t.Fatal(err)
	}
	if replay, err := m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, trust); err != nil || replay {
		t.Fatal(replay, err)
	}
	if replay, err := m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, trust); err != nil || !replay {
		t.Fatal(replay, err)
	}
	if _, err := db.Exec("UPDATE fixture_issuer SET active=0"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, trust); err == nil {
		t.Fatal("revoked issuer replay")
	}
	if _, err := db.Exec("UPDATE fixture_issuer SET active=1"); err != nil {
		t.Fatal(err)
	}
	if migrated {
		keySum := sha256.Sum256(pub)
		keyID := hex.EncodeToString(keySum[:])
		leaseID := hex.EncodeToString(tokenHash[:])
		recipeJSON, err := json.Marshal(recipe)
		if err != nil {
			t.Fatal(err)
		}
		intentJSON, err := json.Marshal(intent)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO worker_checkpoint_issuers(run_id,key_sha256,provider,key_hex,max_artifact_bytes,valid_until) VALUES($1,$2,$3,$4,$5,clock_timestamp()+interval '1 minute')", runID, keyID, "fixture", hex.EncodeToString(pub), 1024); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO worker_checkpoint_admissions(effect_id,run_id,lease_sha256,key_sha256,recipe_payload,intent_payload) VALUES($1,$2,$3,$4,$5,$6)", string(intent.ID), runID, leaseID, keyID, string(recipeJSON), string(intentJSON)); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("INSERT INTO worker_checkpoint_objects(effect_id,reference,payload_hex) VALUES($1,$2,$3)", string(intent.ID), "artifact", hex.EncodeToString(data)); err != nil {
			t.Fatal(err)
		}
		// The fixture initially inserted via a synthetic resolver; remove only
		// that isolated test row to exercise a fresh concurrent registry commit.
		if _, err = db.Exec("DELETE FROM worker_checkpoint_evidence WHERE effect_id=$1", string(intent.ID)); err != nil {
			t.Fatal(err)
		}
		type result struct {
			replay bool
			err    error
		}
		results := make(chan result, 4)
		for i := 0; i < 4; i++ {
			go func() {
				replay, err := m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, resolvePostgresWorkerCheckpoint)
				results <- result{replay, err}
			}()
		}
		winners := 0
		for i := 0; i < 4; i++ {
			r := <-results
			if r.err != nil {
				var pe *pq.Error
				if !errors.As(r.err, &pe) || pe.Code != "40001" {
					t.Fatal(r.err)
				}
			} else if !r.replay {
				winners++
			}
		}
		if winners != 1 {
			t.Fatalf("registry commits: %d", winners)
		}
		// Hold the same locks the writer acquires. A competing policy mutation
		// must time out rather than invalidate the trust snapshot mid-commit.
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		locked, err := resolvePostgresWorkerCheckpoint(ctx, tx, workerCheckpointScope{RunID: runID, LeaseSHA256: leaseID, EffectID: string(intent.ID)})
		if err != nil {
			t.Fatal(err)
		}
		if err = buildrecipe.VerifyCheckpointFromCustody(ctx, locked.Recipe, receipt, locked.Intent, locked.Activation, locked.Policy, sig, locked.Custody); err != nil {
			t.Fatal(err)
		}
		contender, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = contender.Rollback() }()
		if _, err = contender.Exec("SET LOCAL lock_timeout='150ms'"); err != nil {
			t.Fatal(err)
		}
		_, err = contender.Exec("UPDATE worker_checkpoint_issuers SET revoked_at=clock_timestamp() WHERE run_id=$1 AND key_sha256=$2", runID, keyID)
		var pe *pq.Error
		if !errors.As(err, &pe) || pe.Code != "55P03" {
			t.Fatalf("revocation did not contend on policy row: %v", err)
		}
		if err = contender.Rollback(); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if replay, err := m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, resolvePostgresWorkerCheckpoint); err != nil || !replay {
			t.Fatal("registry replay", replay, err)
		}
		if _, err = db.Exec("UPDATE worker_checkpoint_objects SET payload_hex='00' WHERE effect_id=$1", string(intent.ID)); err != nil {
			t.Fatal(err)
		}
		if _, err = m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, resolvePostgresWorkerCheckpoint); err == nil {
			t.Fatal("tampered custody accepted")
		}
		if _, err = db.Exec("UPDATE worker_checkpoint_objects SET payload_hex=$1 WHERE effect_id=$2", hex.EncodeToString(data), string(intent.ID)); err != nil {
			t.Fatal(err)
		}
		// A resolver delaying until after expiry must not publish/replay.
		if _, err = db.Exec("UPDATE agent_runs SET execution_lease_expires_at=clock_timestamp()+interval '250 milliseconds' WHERE id=$1", runID); err != nil {
			t.Fatal(err)
		}
		delayed := func(ctx context.Context, tx *sql.Tx, s workerCheckpointScope) (workerCheckpointTrust, error) {
			trust, err := resolvePostgresWorkerCheckpoint(ctx, tx, s)
			if err != nil {
				return trust, err
			}
			time.Sleep(350 * time.Millisecond)
			return trust, nil
		}
		if _, err = m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, delayed); err == nil {
			t.Fatal("expired during verification accepted")
		}
		if _, err = db.Exec("UPDATE agent_runs SET execution_lease_expires_at=clock_timestamp()+interval '1 minute' WHERE id=$1", runID); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec("UPDATE worker_checkpoint_issuers SET revoked_at=clock_timestamp() WHERE run_id=$1 AND key_sha256=$2", runID, keyID); err != nil {
			t.Fatal(err)
		}
		if _, err = m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, resolvePostgresWorkerCheckpoint); err == nil {
			t.Fatal("registry revocation ignored")
		}
	}
	if _, err := db.Exec("UPDATE agent_runs SET execution_lease_expires_at=$1 WHERE id=$2", now.Add(-time.Second), runID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.recordWorkerCheckpoint(ctx, runID, "fixture-owner", receipt, sig, trust); err == nil {
		t.Fatal("expired token replay")
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM worker_checkpoint_evidence").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestWorkerCheckpointLeasePostgres(t *testing.T) {
	raw := os.Getenv("WORKER_CHECKPOINT_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/worker_checkpoint_test" || u.RawQuery != "sslmode=disable" {
		t.Fatal("refusing non-fixture database")
	}
	db, err := sql.Open("postgres", raw)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(4)
	var name string
	if err = db.QueryRow("SELECT current_database()").Scan(&name); err != nil || name != "worker_checkpoint_test" {
		t.Fatal("wrong database", err)
	}
	if err = goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err = goose.Up(db, "../../../../packages/db/migrations"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSERT INTO organizations(id,name,slug) VALUES ('a0000000-0000-4000-8000-000000000001','A','a')",
		"INSERT INTO users(id,organization_id,email) VALUES ('a0000000-0000-4000-8000-000000000002','a0000000-0000-4000-8000-000000000001','fixture@example.invalid')",
		"INSERT INTO projects(id,organization_id,name,slug) VALUES ('a0000000-0000-4000-8000-000000000003','a0000000-0000-4000-8000-000000000001','A','a')",
		"INSERT INTO repositories(id,project_id,owner,name,full_name,clone_url) VALUES ('a0000000-0000-4000-8000-000000000004','a0000000-0000-4000-8000-000000000003','example','a','example/a','https://example.invalid/a')",
		"INSERT INTO tasks(id,project_id,repository_id,created_by,title) VALUES ('a0000000-0000-4000-8000-000000000005','a0000000-0000-4000-8000-000000000003','a0000000-0000-4000-8000-000000000004','a0000000-0000-4000-8000-000000000002','Fixture')",
		"INSERT INTO agent_runs(id,task_id,status) VALUES ('a0000000-0000-4000-8000-000000000006','a0000000-0000-4000-8000-000000000005','queued')",
	} {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	checkWorkerCheckpointLease(t, db, "a0000000-0000-4000-8000-000000000006", true)
}
