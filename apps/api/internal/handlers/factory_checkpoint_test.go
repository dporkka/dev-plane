package handlers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/execution"
	"github.com/ai-dev-control-plane/execution/buildrecipe"
	"github.com/pressly/goose/v3"
)

type checkpointTestCustody func(context.Context, string, string, string) (io.ReadCloser, error)

func (c checkpointTestCustody) OpenCheckpointArtifact(ctx context.Context, run, provider, ref string) (io.ReadCloser, error) {
	return c(ctx, run, provider, ref)
}

func TestFactoryCheckpointEvidenceFenced(t *testing.T) {
	checkFactoryCheckpointEvidence(t, factoryDraftDB(t))
}

func checkFactoryCheckpointEvidence(t *testing.T, db *sql.DB) {
	t.Helper()
	h, req, prep := preparedClaimFixture(t, db)
	ctx := context.Background()
	ids, err := h.promoteFactoryWork(ctx, req, prep)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, err := h.claimFactoryWork(ctx, req, prep, ids[0], "worker", now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	a, err := h.factoryPlanningActivation(ctx, req, prep, c, now)
	if err != nil {
		t.Fatal(err)
	}
	pin := strings.Repeat("a", 64)
	recipe := buildrecipe.Recipe{Version: 1, Name: "demo", Source: pin, Toolchain: pin, Dependencies: pin, Policy: pin, Target: "linux-amd64-glibc", Style: "go", Packages: []buildrecipe.Package{{Name: "app", Requires: []string{}}}}
	rid, err := recipe.Digest()
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("fixture custody output")
	sum := sha256.Sum256(data)
	checkpoint := buildrecipe.Checkpoint{RecipeDigest: rid, Phase: "build", Package: "app", InputDigest: pin, OutputDigest: hex.EncodeToString(sum[:])}
	intent, err := buildrecipe.NewCheckpointIntent(recipe, "build", "app", pin, a, 1)
	if err != nil {
		t.Fatal(err)
	}
	effect, err := execution.NewEffectReceipt(intent, "fixture-builder", "object-1", data)
	if err != nil {
		t.Fatal(err)
	}
	receipt := buildrecipe.CheckpointReceipt{Checkpoint: checkpoint, Intent: intent, Effect: effect, ArtifactBytes: int64(len(data))}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := receipt.SigningBytes()
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, msg)
	if _, err := h.recordFactoryCheckpointEvidence(ctx, req, prep, c, now, receipt, sig); err == nil {
		t.Fatal("missing trust accepted")
	}
	if _, err = db.Exec("CREATE TABLE checkpoint_test_issuer (active INTEGER NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO checkpoint_test_issuer(active) VALUES(1)"); err != nil {
		t.Fatal(err)
	}
	reads := 0
	h.factoryCheckpointTrust = func(ctx context.Context, tx *sql.Tx, scope factoryCheckpointScope) (factoryCheckpointEvidenceTrust, error) {
		var active int
		if err := tx.QueryRowContext(ctx, "SELECT active FROM checkpoint_test_issuer").Scan(&active); err != nil {
			return factoryCheckpointEvidenceTrust{}, err
		}
		if active != 1 || scope.OrganizationID != req.OrganizationID || scope.PreparationID != prep || scope.Activation != a || scope.EffectID != string(intent.ID) {
			return factoryCheckpointEvidenceTrust{}, errFactoryAdmission
		}
		return factoryCheckpointEvidenceTrust{Recipe: recipe, Intent: intent, Policy: buildrecipe.ReceiptIssuerPolicy{Provider: "fixture-builder", Key: pub, MaxArtifactBytes: 1024}, Custody: checkpointTestCustody(func(_ context.Context, run, provider, ref string) (io.ReadCloser, error) {
			reads++
			if run != a.RunID || provider != "fixture-builder" || ref != "object-1" {
				return nil, errFactoryAdmission
			}
			return io.NopCloser(bytes.NewReader(data)), nil
		})}, nil
	}
	if _, err := h.recordFactoryCheckpointEvidence(ctx, req, prep, c, now, receipt, make([]byte, 64)); err == nil {
		t.Fatal("bad signature accepted")
	}
	if reads != 0 {
		t.Fatal("invalid signature opened custody")
	}
	if replay, err := h.recordFactoryCheckpointEvidence(ctx, req, prep, c, now, receipt, sig); err != nil || replay {
		t.Fatal(replay, err)
	}
	if replay, err := h.recordFactoryCheckpointEvidence(ctx, req, prep, c, now, receipt, sig); err != nil || !replay {
		t.Fatal(replay, err)
	}
	if _, err = db.Exec("UPDATE checkpoint_test_issuer SET active=0"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.recordFactoryCheckpointEvidence(ctx, req, prep, c, now, receipt, sig); err == nil {
		t.Fatal("revoked issuer accepted")
	}
	if _, err = db.Exec("UPDATE checkpoint_test_issuer SET active=1"); err != nil {
		t.Fatal(err)
	}
	next, err := h.claimFactoryWork(ctx, req, prep, ids[0], "next", now.Add(time.Minute), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.recordFactoryCheckpointEvidence(ctx, req, prep, c, now.Add(time.Minute), receipt, sig); err == nil {
		t.Fatal("stale claim accepted")
	}
	if _, err := h.recordFactoryCheckpointEvidence(ctx, req, prep, next, now.Add(time.Minute), receipt, sig); err == nil {
		t.Fatal("old receipt accepted by new generation")
	}
	for table, want := range map[string]int{"factory_checkpoint_evidence": 1, "factory_work_landings": 0, "agent_runs": 0, "model_attempt_authorities": 0} {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil || n != want {
			t.Fatal(table, n, err)
		}
	}
}

func TestFactoryCheckpointEvidencePostgres(t *testing.T) {
	raw := os.Getenv("FACTORY_CHECKPOINT_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "127.0.0.1" || u.Path != "/factory_checkpoint_test" || u.RawQuery != "sslmode=disable" {
		t.Fatal("refusing non-disposable database")
	}
	db, err := sql.Open("postgres", raw)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err = db.QueryRow("SELECT current_database()").Scan(&name); err != nil || name != "factory_checkpoint_test" {
		t.Fatal("wrong database", err)
	}
	if err = goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err = goose.Up(db, "../../../../packages/db/migrations"); err != nil {
		t.Fatal(err)
	}
	seedFactoryDraftDB(t, db)
	checkFactoryCheckpointEvidence(t, db)
}
