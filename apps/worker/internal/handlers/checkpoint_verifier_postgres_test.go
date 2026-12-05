package handlers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/lib/pq"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/execution"
	"github.com/ai-dev-control-plane/execution/buildrecipe"
)

func checkpointClientCert(t *testing.T, serial int64) (tls.Certificate, *x509.Certificate) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(serial), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(nil, template, template, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}, leaf
}

func TestCheckpointVerifierPostgres(t *testing.T) {
	raw := os.Getenv("WORKER_CHECKPOINT_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires fresh disposable PostgreSQL after checkpoint fixture")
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
	const run = "a0000000-0000-4000-8000-000000000006"
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var name string
	if err = db.QueryRowContext(ctx, "SELECT current_database()").Scan(&name); err != nil || name != "worker_checkpoint_test" {
		t.Fatal("wrong database", err)
	}
	// Earlier migrated fixture deliberately expires its lease. Reset only this
	// isolated run before provisioning the immutable boundaries.
	if _, err = db.ExecContext(ctx, "UPDATE agent_runs SET execution_lease_expires_at=clock_timestamp()+interval '2 minutes' WHERE id=$1", run); err != nil {
		t.Fatal(err)
	}
	pin := strings.Repeat("a", 64)
	recipe := buildrecipe.Recipe{Version: 1, Name: "demo", Source: pin, Toolchain: pin, Dependencies: pin, Policy: pin, Target: "linux-amd64-glibc", Style: "go", Packages: []buildrecipe.Package{{Name: "app", Requires: []string{}}}}
	rid, err := recipe.Digest()
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("verifier artifact")
	sum := sha256.Sum256(data)
	a := execution.Activation{RunID: run, ID: "admitted-activation", Epoch: 3}
	intent, err := buildrecipe.NewCheckpointIntent(recipe, "build", "app", pin, a, 2)
	if err != nil {
		t.Fatal(err)
	}
	effect, err := execution.NewEffectReceipt(intent, "fixture", "verifier-artifact", data)
	if err != nil {
		t.Fatal(err)
	}
	receipt := buildrecipe.CheckpointReceipt{Checkpoint: buildrecipe.Checkpoint{RecipeDigest: rid, Phase: "build", Package: "app", InputDigest: pin, OutputDigest: hex.EncodeToString(sum[:])}, Intent: intent, Effect: effect, ArtifactBytes: int64(len(data))}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := receipt.SigningBytes()
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, msg)
	keySum := sha256.Sum256(pub)
	tokenSum := sha256.Sum256([]byte("fixture-owner"))
	keyID := hex.EncodeToString(keySum[:])
	recipeJSON, err := json.Marshal(recipe)
	if err != nil {
		t.Fatal(err)
	}
	intentJSON, err := json.Marshal(intent)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"checkpoint_roles.sql", "checkpoint_service_roles.sql", "checkpoint_verifier_lock.sql"} {
		script, err := os.ReadFile("../../../../packages/db/qualification/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.ExecContext(ctx, string(script)); err != nil {
			t.Fatal(f, err)
		}
	}
	for _, q := range []string{
		"CREATE ROLE checkpoint_rpc_verifier LOGIN INHERIT PASSWORD 'fixture-only'",
		"CREATE ROLE checkpoint_rpc_worker LOGIN INHERIT PASSWORD 'fixture-only'",
		"CREATE ROLE checkpoint_rpc_foreign LOGIN INHERIT PASSWORD 'fixture-only'",
		"GRANT devplane_checkpoint_verifier TO checkpoint_rpc_verifier,checkpoint_rpc_foreign",
		"GRANT devplane_checkpoint_worker TO checkpoint_rpc_worker",
		"INSERT INTO organizations(id,name,slug) VALUES ('b0000000-0000-4000-8000-000000000001','B','b')",
		"INSERT INTO devplane_checkpoint_service_tenants(login_role,login_oid,organization_id) SELECT rolname,oid,'a0000000-0000-4000-8000-000000000001'::uuid FROM pg_roles WHERE rolname IN ('checkpoint_rpc_verifier','checkpoint_rpc_worker')",
		"INSERT INTO devplane_checkpoint_service_tenants(login_role,login_oid,organization_id) SELECT rolname,oid,'b0000000-0000-4000-8000-000000000001'::uuid FROM pg_roles WHERE rolname='checkpoint_rpc_foreign'",
	} {
		if _, err = db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO worker_checkpoint_issuers(run_id,key_sha256,provider,key_hex,max_artifact_bytes,valid_until) VALUES($1,$2,$3,$4,1024,clock_timestamp()+interval '2 minutes')", run, keyID, "fixture", hex.EncodeToString(pub)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO worker_checkpoint_admissions(effect_id,run_id,lease_sha256,key_sha256,recipe_payload,intent_payload) VALUES($1,$2,$3,$4,$5,$6)", string(intent.ID), run, hex.EncodeToString(tokenSum[:]), keyID, string(recipeJSON), string(intentJSON)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO worker_checkpoint_objects(effect_id,reference,payload_hex) VALUES($1,$2,$3)", string(intent.ID), "verifier-artifact", hex.EncodeToString(data)); err != nil {
		t.Fatal(err)
	}
	open := func(role string) *sql.DB {
		t.Helper()
		v := *u
		v.User = url.UserPassword(role, "fixture-only")
		conn, err := sql.Open("postgres", v.String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		var identity string
		if err = conn.QueryRowContext(ctx, "SELECT session_user").Scan(&identity); err != nil || identity != role {
			t.Fatal(identity, err)
		}
		return conn
	}
	verifier := open("checkpoint_rpc_verifier")
	worker := open("checkpoint_rpc_worker")
	foreign := open("checkpoint_rpc_foreign")
	var expiry sql.NullTime
	if err = worker.QueryRowContext(ctx, "SELECT public.devplane_checkpoint_lock_run($1::uuid,$2)", run, "fixture-owner").Scan(&expiry); err == nil {
		t.Fatal("ordinary worker obtained verifier lock")
	}
	if err = foreign.QueryRowContext(ctx, "SELECT public.devplane_checkpoint_lock_run($1::uuid,$2)", run, "fixture-owner").Scan(&expiry); err != nil || expiry.Valid {
		t.Fatal("foreign verifier obtained lease", err)
	}
	if err = verifier.QueryRowContext(ctx, "SELECT execution_lease_token FROM agent_runs WHERE id=$1", run).Scan(new(string)); err == nil {
		t.Fatal("verifier has broad run access")
	}
	// A verifier transaction must fence the existing tenant mapping and
	// run ownership chain, not only observe them in a serializable snapshot.
	scopeTx, err := verifier.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = scopeTx.Rollback() }()
	expiry, err = lockVerifierCheckpointRun(ctx, scopeTx, run, "fixture-owner")
	if err != nil || !expiry.Valid {
		t.Fatal("scope lock", expiry, err)
	}
	for _, q := range []string{
		"UPDATE devplane_checkpoint_service_tenants SET organization_id='b0000000-0000-4000-8000-000000000001' WHERE login_role='checkpoint_rpc_verifier'",
		"UPDATE projects SET organization_id='b0000000-0000-4000-8000-000000000001' WHERE id='a0000000-0000-4000-8000-000000000003'",
		"UPDATE tasks SET deleted_at=clock_timestamp() WHERE id='a0000000-0000-4000-8000-000000000005'",
		"UPDATE repositories SET name='changed' WHERE id='a0000000-0000-4000-8000-000000000004'",
	} {
		change, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = change.ExecContext(ctx, "SET LOCAL lock_timeout='100ms'"); err != nil {
			_ = change.Rollback()
			t.Fatal(err)
		}
		_, err = change.ExecContext(ctx, q)
		_ = change.Rollback()
		var pe *pq.Error
		if !errors.As(err, &pe) || pe.Code != "55P03" {
			t.Fatalf("ownership change was not fenced: %s: %v", q, err)
		}
	}
	if err = scopeTx.Rollback(); err != nil {
		t.Fatal(err)
	}
	// A committed mapping transfer must deny the old tenant immediately.
	if _, err = db.ExecContext(ctx, "UPDATE devplane_checkpoint_service_tenants SET organization_id='b0000000-0000-4000-8000-000000000001' WHERE login_role='checkpoint_rpc_verifier'"); err != nil {
		t.Fatal(err)
	}
	if err = verifier.QueryRowContext(ctx, "SELECT public.devplane_checkpoint_lock_run($1::uuid,$2)", run, "fixture-owner").Scan(&expiry); err != nil || expiry.Valid {
		t.Fatal("reassigned verifier retained access", expiry, err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE devplane_checkpoint_service_tenants SET organization_id='a0000000-0000-4000-8000-000000000001' WHERE login_role='checkpoint_rpc_verifier'"); err != nil {
		t.Fatal(err)
	}
	// A real issuer revocation must wait for the existing resolver's
	// shared lock. Roll back the attempted mutation; the final HTTP
	// revocation test below checks committed revocation.
	issuerTx, err := verifier.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = issuerTx.Rollback() }()
	expiry, err = lockVerifierCheckpointRun(ctx, issuerTx, run, "fixture-owner")
	if err != nil || !expiry.Valid {
		t.Fatal("issuer lock", expiry, err)
	}
	if _, err = resolvePostgresWorkerCheckpoint(ctx, issuerTx, workerCheckpointScope{RunID: run, LeaseSHA256: hex.EncodeToString(tokenSum[:]), EffectID: string(intent.ID)}); err != nil {
		t.Fatal(err)
	}
	revokeTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = revokeTx.Rollback() }()
	if _, err = revokeTx.ExecContext(ctx, "SET LOCAL lock_timeout='100ms'"); err != nil {
		t.Fatal(err)
	}
	_, err = revokeTx.ExecContext(ctx, "UPDATE worker_checkpoint_issuers SET revoked_at=clock_timestamp() WHERE run_id=$1 AND key_sha256=$2", run, keyID)
	var revokeErr *pq.Error
	if !errors.As(err, &revokeErr) || revokeErr.Code != "55P03" {
		t.Fatal("concurrent revocation not fenced", err)
	}
	if err = revokeTx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err = issuerTx.Rollback(); err != nil {
		t.Fatal(err)
	}
	cert, leaf := checkpointClientCert(t, 1)
	unpinned, other := checkpointClientCert(t, 2)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	pool.AddCert(other)
	h, err := NewCheckpointVerifierHandler(verifier, map[[32]byte]string{sha256.Sum256(leaf.Raw): run})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(h)
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	srv.StartTLS()
	defer srv.Close()
	send := func(c *tls.Certificate, r checkpointVerifierRequest) (int, string, error) {
		body, err := json.Marshal(r)
		if err != nil {
			return 0, "", err
		}
		transport := srv.Client().Transport.(*http.Transport).Clone()
		defer transport.CloseIdleConnections()
		if c != nil {
			transport.TLSClientConfig.Certificates = []tls.Certificate{*c}
		}
		client := &http.Client{Transport: transport, Timeout: 6 * time.Second}
		resp, err := client.Post(srv.URL+checkpointVerifierPath, "application/json", bytes.NewReader(body))
		if err != nil {
			return 0, "", err
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), err
	}
	request := checkpointVerifierRequest{RunID: run, LeaseToken: "fixture-owner", Receipt: receipt, Signature: sig}
	if _, _, err = send(nil, request); err == nil {
		t.Fatal("missing cert handshake succeeded")
	}
	if code, _, err := send(&unpinned, request); err != nil || code != 401 {
		t.Fatal("unpinned client", code, err)
	}
	bad := request
	bad.Signature = make([]byte, 64)
	if code, _, err := send(&cert, bad); err != nil || code != 409 {
		t.Fatal("bad signature", code, err)
	}
	bad = request
	bad.LeaseToken = "wrong"
	if code, _, err := send(&cert, bad); err != nil || code != 409 {
		t.Fatal("bad lease", code, err)
	}
	// A foreign verifier has INSERT but RLS must deny another tenant.
	if _, err = foreign.ExecContext(ctx, "INSERT INTO worker_checkpoint_evidence(effect_id,run_id,lease_sha256,receipt_payload,signature_hex,issuer_key_sha256,created_at) VALUES($1,$2,$3,$4,$5,$6,$7)", "foreign-forgery", run, hex.EncodeToString(tokenSum[:]), "{}", hex.EncodeToString(sig), keyID, "fixture"); err == nil {
		t.Fatal("foreign verifier inserted evidence")
	}
	// Cancellation while waiting for the actual run row must roll back.
	blocker, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blocker.Rollback() }()
	var locked string
	if err = blocker.QueryRowContext(ctx, "SELECT id FROM agent_runs WHERE id=$1 FOR UPDATE", run).Scan(&locked); err != nil {
		t.Fatal(err)
	}
	short, cancelShort := context.WithTimeout(ctx, 150*time.Millisecond)
	m := NewRunLeaseManager(verifier, nil)
	_, err = m.recordWorkerCheckpointWithLock(short, run, "fixture-owner", receipt, sig, resolvePostgresWorkerCheckpoint, lockVerifierCheckpointRun)
	cancelShort()
	if err == nil {
		t.Fatal("canceled lease lock accepted")
	}
	if err = blocker.Rollback(); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM worker_checkpoint_evidence WHERE effect_id=$1", string(intent.ID)).Scan(&n); err != nil || n != 0 {
		t.Fatal("invalid evidence", n, err)
	}
	if code, body, err := send(&cert, request); err != nil || code != 200 || body != "{\"replay\":false}\n" {
		t.Fatal("commit", code, body, err)
	}
	if code, body, err := send(&cert, request); err != nil || code != 200 || body != "{\"replay\":true}\n" {
		t.Fatal("replay", code, body, err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE worker_checkpoint_issuers SET revoked_at=clock_timestamp() WHERE run_id=$1 AND key_sha256=$2", run, keyID); err != nil {
		t.Fatal(err)
	}
	if code, _, err := send(&cert, request); err != nil || code != 409 {
		t.Fatal("revocation", code, err)
	}
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM worker_checkpoint_evidence WHERE effect_id=$1", string(intent.ID)).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
