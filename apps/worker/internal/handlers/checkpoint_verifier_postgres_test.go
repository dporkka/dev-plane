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
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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

// The fixture CA is deliberately ephemeral and independent of the verifier.
func checkpointFixtureCA(t *testing.T) (*x509.Certificate, func(int64, time.Duration) (tls.Certificate, *x509.Certificate)) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(100), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	der, err := x509.CreateCertificate(nil, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return ca, func(serial int64, lifetime time.Duration) (tls.Certificate, *x509.Certificate) {
		t.Helper()
		pub, key, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		leafTmpl := &x509.Certificate{SerialNumber: big.NewInt(serial), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(lifetime), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
		raw, err := x509.CreateCertificate(nil, leafTmpl, ca, pub, priv)
		if err != nil {
			t.Fatal(err)
		}
		leaf, err := x509.ParseCertificate(raw)
		if err != nil {
			t.Fatal(err)
		}
		return tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: key}, leaf
	}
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
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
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
	for _, f := range []string{"checkpoint_roles.sql", "checkpoint_service_roles.sql", "checkpoint_verifier_lock.sql", "checkpoint_client_registry.sql", "checkpoint_commit_deadline.sql"} {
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
	ca, issue := checkpointFixtureCA(t)
	cert, leaf := issue(1, 5*time.Minute)
	unpinned, other := issue(2, 5*time.Minute)
	expired, expiredLeaf := issue(3, 5*time.Minute)
	pool := x509.NewCertPool()
	pool.AddCert(ca)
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
	// Host with the actual restricted verifier connection, not an owner login.
	if err = checkpointHostDB(ctx, verifier); err != nil {
		t.Fatal("verifier preflight", err)
	}
	if err = checkpointHostDB(ctx, worker); err == nil {
		t.Fatal("worker passed host preflight")
	}
	if err = checkpointHostDB(ctx, db); err == nil {
		t.Fatal("owner passed host preflight")
	}
	oldPin := sha256.Sum256(leaf.Raw)
	nextPin := sha256.Sum256(other.Raw)
	register := func(pin [32]byte) {
		t.Helper()
		if _, err = db.ExecContext(ctx, "INSERT INTO devplane_checkpoint_clients(cert_sha256,effect_id,valid_until) VALUES($1,$2,clock_timestamp()+interval '1 minute')", hex.EncodeToString(pin[:]), string(intent.ID)); err != nil {
			t.Fatal(err)
		}
	}
	register(oldPin)
	// No application role may register a certificate.
	if _, err = verifier.ExecContext(ctx, "INSERT INTO devplane_checkpoint_clients(cert_sha256,effect_id,valid_until) VALUES($1,$2,clock_timestamp()+interval '1 minute')", hex.EncodeToString(nextPin[:]), string(intent.ID)); err == nil {
		t.Fatal("verifier self-provisioned certificate")
	}
	// Use a separate admitted effect for a real driver-level lost COMMIT
	// response. Keep the original effect untouched for the SIGKILL/WAL lane.
	ackIntent, err := buildrecipe.NewCheckpointIntent(recipe, "build", "app", pin, a, 3)
	if err != nil {
		t.Fatal(err)
	}
	ackEffect, err := execution.NewEffectReceipt(ackIntent, "fixture", "verifier-ack-artifact", data)
	if err != nil {
		t.Fatal(err)
	}
	ackReceipt := receipt
	ackReceipt.Intent = ackIntent
	ackReceipt.Effect = ackEffect
	ackMsg, err := ackReceipt.SigningBytes()
	if err != nil {
		t.Fatal(err)
	}
	ackSig := ed25519.Sign(priv, ackMsg)
	ackIntentJSON, err := json.Marshal(ackIntent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO worker_checkpoint_admissions(effect_id,run_id,lease_sha256,key_sha256,recipe_payload,intent_payload) VALUES($1,$2,$3,$4,$5,$6)", string(ackIntent.ID), run, hex.EncodeToString(tokenSum[:]), keyID, string(recipeJSON), string(ackIntentJSON)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO worker_checkpoint_objects(effect_id,reference,payload_hex) VALUES($1,$2,$3)", string(ackIntent.ID), "verifier-ack-artifact", hex.EncodeToString(data)); err != nil {
		t.Fatal(err)
	}
	ackCert, ackLeaf := issue(4, 5*time.Minute)
	ackPin := sha256.Sum256(ackLeaf.Raw)
	if _, err = db.ExecContext(ctx, "INSERT INTO devplane_checkpoint_clients(cert_sha256,effect_id,valid_until) VALUES($1,$2,clock_timestamp()+interval '1 minute')", hex.EncodeToString(ackPin[:]), string(ackIntent.ID)); err != nil {
		t.Fatal(err)
	}
	ackDB, dropped := checkpointDropCommitAck(ctx, t, u)
	ackServer := httptest.NewUnstartedServer(newRegistryCheckpointVerifierHandler(ackDB))
	ackServer.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	ackServer.StartTLS()
	defer ackServer.Close()
	ackRequest := checkpointVerifierRequest{RunID: run, LeaseToken: "fixture-owner", Receipt: ackReceipt, Signature: ackSig}
	sendAck := func(server *httptest.Server) (int, string, error) {
		body, err := json.Marshal(ackRequest)
		if err != nil {
			return 0, "", err
		}
		transport := server.Client().Transport.(*http.Transport).Clone()
		defer transport.CloseIdleConnections()
		transport.TLSClientConfig.Certificates = []tls.Certificate{ackCert}
		resp, err := (&http.Client{Transport: transport, Timeout: 8 * time.Second}).Post(server.URL+checkpointVerifierPath, "application/json", bytes.NewReader(body))
		if err != nil {
			return 0, "", err
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), err
	}
	// First drop the frontend COMMIT entirely: the same admitted effect
	// must have no durable evidence, then the existing postcommit loss test
	// retries it as a fresh transaction.
	preDB, preDropped := checkpointFrontendCommit(ctx, t, u, func() (bool, error) { return false, nil })
	preServer := httptest.NewUnstartedServer(newRegistryCheckpointVerifierHandler(preDB))
	preServer.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	preServer.StartTLS()
	defer preServer.Close()
	if code, _, err := sendAck(preServer); err != nil || code != 409 {
		t.Fatal("unsent COMMIT not rejected", code, err)
	}
	select {
	case err = <-preDropped:
		if err != nil {
			t.Fatal("frontend COMMIT not intercepted", err)
		}
	case <-ctx.Done():
		t.Fatal("frontend relay incomplete")
	}
	// The database connection is closed before forwarding COMMIT. Lock the
	// run in a new transaction to wait for rollback before inspecting evidence.
	rollbackFence, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rollbackFence.Rollback() }()
	if err = rollbackFence.QueryRowContext(ctx, "SELECT id FROM agent_runs WHERE id=$1 FOR UPDATE", run).Scan(&locked); err != nil {
		t.Fatal(err)
	}
	if err = rollbackFence.QueryRowContext(ctx, "SELECT COUNT(*) FROM worker_checkpoint_evidence WHERE effect_id=$1", string(ackIntent.ID)).Scan(&n); err != nil || n != 0 {
		t.Fatal("unsent COMMIT persisted evidence", n, err)
	}
	if err = rollbackFence.Rollback(); err != nil {
		t.Fatal(err)
	}
	t.Log("frontend COMMIT dropped before PostgreSQL; zero durable evidence before retry")
	if code, _, err := sendAck(ackServer); err != nil || code != 409 {
		t.Fatal("lost COMMIT acknowledgement not rejected", code, err)
	}
	select {
	case err = <-dropped:
		if err != nil {
			t.Fatal("relay did not observe COMMIT", err)
		}
	case <-ctx.Done():
		t.Fatal("relay did not complete")
	}
	var ackRaw, ackSigHex string
	if err = db.QueryRowContext(ctx, "SELECT receipt_payload,signature_hex FROM worker_checkpoint_evidence WHERE effect_id=$1", string(ackIntent.ID)).Scan(&ackRaw, &ackSigHex); err != nil {
		t.Fatal(err)
	}
	expectedAck, err := json.Marshal(ackReceipt)
	if err != nil || ackRaw != string(expectedAck) || ackSigHex != hex.EncodeToString(ackSig) {
		t.Fatal("lost acknowledgement durable receipt mismatch", err)
	}
	reconciler := httptest.NewUnstartedServer(newRegistryCheckpointVerifierHandler(verifier))
	reconciler.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	reconciler.StartTLS()
	defer reconciler.Close()
	if code, body, err := sendAck(reconciler); err != nil || code != 200 || body != "{\"replay\":true}\n" {
		t.Fatal("driver acknowledgement reconciliation", code, body, err)
	}
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM worker_checkpoint_evidence WHERE effect_id=$1", string(ackIntent.ID)).Scan(&n); err != nil || n != 1 {
		t.Fatal("ambiguous commit evidence count", n, err)
	}
	t.Log("PostgreSQL COMMIT CommandComplete dropped; durable exact receipt replayed once")
	// Separate fresh effects test all four independently limiting deadlines.
	// A fifth case exercises a replay, which must also arm the deferred fence.
	for idx, mode := range []string{"lease", "registration", "issuer", "leaf", "replay"} {
		lateIntent, err := buildrecipe.NewCheckpointIntent(recipe, "build", "app", pin, a, uint32(10+idx))
		if err != nil {
			t.Fatal(err)
		}
		lateEffect, err := execution.NewEffectReceipt(lateIntent, "fixture", "verifier-late-artifact", data)
		if err != nil {
			t.Fatal(err)
		}
		lateReceipt := receipt
		lateReceipt.Intent = lateIntent
		lateReceipt.Effect = lateEffect
		latePriv := priv
		lateKeyID := keyID
		var limit time.Time
		if mode == "issuer" {
			pub, key, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			latePriv = key
			sum := sha256.Sum256(pub)
			lateKeyID = hex.EncodeToString(sum[:])
			if err = db.QueryRowContext(ctx, "INSERT INTO worker_checkpoint_issuers(run_id,key_sha256,provider,key_hex,max_artifact_bytes,valid_until) VALUES($1,$2,$3,$4,1024,clock_timestamp()+interval '3 seconds') RETURNING valid_until", run, lateKeyID, "fixture", hex.EncodeToString(pub)).Scan(&limit); err != nil {
				t.Fatal(err)
			}
		}
		if mode == "replay" {
			lateIntent = ackIntent
			lateReceipt = ackReceipt
		} else {
			lateJSON, err := json.Marshal(lateIntent)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.ExecContext(ctx, "INSERT INTO worker_checkpoint_admissions(effect_id,run_id,lease_sha256,key_sha256,recipe_payload,intent_payload) VALUES($1,$2,$3,$4,$5,$6)", string(lateIntent.ID), run, hex.EncodeToString(tokenSum[:]), lateKeyID, string(recipeJSON), string(lateJSON)); err != nil {
				t.Fatal(err)
			}
			if _, err = db.ExecContext(ctx, "INSERT INTO worker_checkpoint_objects(effect_id,reference,payload_hex) VALUES($1,$2,$3)", string(lateIntent.ID), "verifier-late-artifact", hex.EncodeToString(data)); err != nil {
				t.Fatal(err)
			}
		}
		lateMsg, err := lateReceipt.SigningBytes()
		if err != nil {
			t.Fatal(err)
		}
		lifetime := 5 * time.Minute
		if mode == "leaf" {
			lifetime = 3 * time.Second
		}
		lateCert, lateLeaf := issue(int64(10+idx), lifetime)
		latePin := sha256.Sum256(lateLeaf.Raw)
		var registration time.Time
		seconds := 60
		if mode == "registration" || mode == "replay" {
			seconds = 3
		}
		if err = db.QueryRowContext(ctx, "INSERT INTO devplane_checkpoint_clients(cert_sha256,effect_id,valid_until) VALUES($1,$2,clock_timestamp()+$3*interval '1 second') RETURNING valid_until", hex.EncodeToString(latePin[:]), string(lateIntent.ID), seconds).Scan(&registration); err != nil {
			t.Fatal(err)
		}
		switch mode {
		case "lease":
			if err = db.QueryRowContext(ctx, "UPDATE agent_runs SET execution_lease_expires_at=clock_timestamp()+interval '3 seconds' WHERE id=$1 RETURNING execution_lease_expires_at", run).Scan(&limit); err != nil {
				t.Fatal(err)
			}
		case "registration", "replay":
			limit = registration
		case "leaf":
			limit = lateLeaf.NotAfter
		}
		reached := make(chan struct{}, 1)
		lateDB, lateDone := checkpointFrontendCommit(ctx, t, u, func() (bool, error) {
			until := time.Now().Add(4 * time.Second)
			for {
				var expired bool
				if err := db.QueryRowContext(ctx, "SELECT clock_timestamp()>=$1", limit).Scan(&expired); err != nil {
					return false, err
				}
				if expired {
					reached <- struct{}{}
					return true, nil
				}
				if time.Now().After(until) {
					return false, errors.New("fixture deadline did not expire")
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
		lateServer := httptest.NewUnstartedServer(newRegistryCheckpointVerifierHandler(lateDB))
		lateServer.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
		lateServer.StartTLS()
		defer lateServer.Close()
		ackCert = lateCert
		ackRequest = checkpointVerifierRequest{RunID: run, LeaseToken: "fixture-owner", Receipt: lateReceipt, Signature: ed25519.Sign(latePriv, lateMsg)}
		lateCode, _, err := sendAck(lateServer)
		if err != nil {
			t.Fatal(mode, "late commit transport", err)
		}
		select {
		case <-reached:
		case <-ctx.Done():
			t.Fatal(mode, "COMMIT not delayed beyond deadline")
		}
		if err = lateDB.Close(); err != nil {
			t.Fatal(err)
		}
		select {
		case err = <-lateDone:
			if err != nil {
				t.Fatal(mode, "late relay", err)
			}
		case <-ctx.Done():
			t.Fatal("late relay incomplete")
		}
		expected := 0
		if mode == "replay" {
			expected = 1
		}
		if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM worker_checkpoint_evidence WHERE effect_id=$1", string(lateIntent.ID)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if lateCode != 409 || n != expected {
			t.Fatal("strict transaction-end deadline violated", mode, lateCode, n)
		}
		t.Logf("delayed COMMIT rejected: %s, evidence count %d", mode, n)
		if mode == "lease" {
			if _, err = db.ExecContext(ctx, "UPDATE agent_runs SET execution_lease_expires_at=clock_timestamp()+interval '2 minutes' WHERE id=$1", run); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM devplane_checkpoint_commit_fences").Scan(&n); err != nil || n != 0 {
		t.Fatal("durable fence residue", n, err)
	}
	if err = verifier.QueryRowContext(ctx, "SELECT count(*) FROM devplane_checkpoint_commit_fences").Scan(&n); err == nil {
		t.Fatal("verifier can read private fences")
	}
	if _, err = verifier.ExecContext(ctx, "DELETE FROM devplane_checkpoint_commit_fences"); err == nil {
		t.Fatal("verifier can delete private fences")
	}

	crashAddress, crash := startCheckpointCrashChild(ctx, t, u, srv.TLS.Certificates[0], ca)
	var listener net.Listener
	var stopHost context.CancelFunc
	var hostDone chan error
	hostSend := func(c *tls.Certificate, r checkpointVerifierRequest) (int, string, error) {
		body, err := json.Marshal(r)
		if err != nil {
			return 0, "", err
		}
		transport := srv.Client().Transport.(*http.Transport).Clone()
		defer transport.CloseIdleConnections()
		if c != nil {
			transport.TLSClientConfig.Certificates = []tls.Certificate{*c}
		}
		client := &http.Client{Transport: transport, Timeout: 8 * time.Second}
		resp, err := client.Post("https://"+listener.Addr().String()+checkpointVerifierPath, "application/json", bytes.NewReader(body))
		if err != nil {
			return 0, "", err
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), err
	}
	// Submit through real TLS but deliberately do not read the response.
	// Observe the durable commit from another connection, close the client
	// socket, restart the hosting layer, then reconcile by exact replay.
	rawRequest, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	cfg := srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	cfg.Certificates = []tls.Certificate{cert}
	wire, err := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", crashAddress, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = wire.Close() }()
	req, err := http.NewRequest("POST", "https://"+crashAddress+checkpointVerifierPath, bytes.NewReader(rawRequest))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Close = true
	if err = req.Write(wire); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM worker_checkpoint_evidence WHERE effect_id=$1", string(intent.ID)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("unacknowledged commit not observed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err = wire.Close(); err != nil {
		t.Fatal(err)
	}
	crash()
	t.Log("SIGKILL after durable commit and before client acknowledgement")
	// Optional externally orchestrated database crash/restart. No container
	// command or restart authority is exposed to the verifier or test child.
	if dir := os.Getenv("CHECKPOINT_DB_RESTART_FIXTURE_DIR"); dir != "" {
		if err = os.WriteFile(filepath.Join(dir, "committed"), []byte("checkpoint committed"), 0600); err != nil {
			t.Fatal(err)
		}
		waitUntil := time.Now().Add(15 * time.Second)
		for {
			if _, err = os.Stat(filepath.Join(dir, "restarted")); err == nil {
				break
			}
			if time.Now().After(waitUntil) {
				t.Fatal("database restart not confirmed")
			}
			time.Sleep(20 * time.Millisecond)
		}
		// A new connection observes the same exact durable receipt and signature.
		fresh, err := sql.Open("postgres", raw)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = fresh.Close() }()
		var persisted, sigHex string
		if err = fresh.QueryRowContext(ctx, "SELECT receipt_payload,signature_hex FROM worker_checkpoint_evidence WHERE effect_id=$1", string(intent.ID)).Scan(&persisted, &sigHex); err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(receipt)
		if err != nil || persisted != string(want) || sigHex != hex.EncodeToString(sig) {
			t.Fatal("durable evidence mismatch after database restart", err)
		}
		t.Log("exact signed checkpoint recovered after external database restart")
	}

	listener, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	hostCtx, stopHost := context.WithCancel(ctx)
	defer stopHost()
	hostDone = make(chan error, 1)
	go func() {
		hostDone <- ServeCheckpointVerifier(hostCtx, listener, verifier, srv.TLS.Certificates[0], pool)
	}()
	if code, body, err := hostSend(&cert, request); err != nil || code != 200 || body != "{\"replay\":true}\n" {
		t.Fatal("restarted host replay", code, body, err)
	}
	if code, body, err := send(&cert, request); err != nil || code != 200 || body != "{\"replay\":true}\n" {
		t.Fatal("original verifier replay", code, body, err)
	}

	if code, _, err := hostSend(&unpinned, request); err != nil || code != 409 {
		t.Fatal("unregistered certificate", code, err)
	}
	// Cert rotation is an owner-controlled new immutable registration,
	// followed by irreversible revocation of the prior fingerprint.
	register(nextPin)
	certTx, err := verifier.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = certTx.Rollback() }()
	if err = certTx.QueryRowContext(ctx, "SELECT devplane_checkpoint_lock_client($1::uuid,$2,$3,$4)", run, "fixture-owner", string(intent.ID), hex.EncodeToString(oldPin[:])).Scan(&expiry); err != nil || !expiry.Valid {
		t.Fatal("certificate fence", err)
	}
	shortCert, cancelCert := context.WithTimeout(ctx, 150*time.Millisecond)
	_, err = db.ExecContext(shortCert, "UPDATE devplane_checkpoint_clients SET revoked_at=clock_timestamp() WHERE cert_sha256=$1", hex.EncodeToString(oldPin[:]))
	cancelCert()
	if err == nil {
		t.Fatal("certificate revoked through held fence")
	}
	if err = certTx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE devplane_checkpoint_clients SET revoked_at=clock_timestamp() WHERE cert_sha256=$1", hex.EncodeToString(oldPin[:])); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE devplane_checkpoint_clients SET revoked_at=NULL WHERE cert_sha256=$1", hex.EncodeToString(oldPin[:])); err == nil {
		t.Fatal("certificate resurrected")
	}
	if code, _, err := hostSend(&cert, request); err != nil || code != 409 {
		t.Fatal("revoked certificate", code, err)
	}
	if code, body, err := hostSend(&unpinned, request); err != nil || code != 200 || body != "{\"replay\":true}\n" {
		t.Fatal("rotated certificate", code, body, err)
	}
	expiredPin := sha256.Sum256(expiredLeaf.Raw)
	if _, err = db.ExecContext(ctx, "INSERT INTO devplane_checkpoint_clients(cert_sha256,effect_id,valid_until) VALUES($1,$2,clock_timestamp()-interval '1 second')", hex.EncodeToString(expiredPin[:]), string(intent.ID)); err != nil {
		t.Fatal(err)
	}
	if code, _, err := hostSend(&expired, request); err != nil || code != 409 {
		t.Fatal("expired registration", code, err)
	}
	// Actual SQL function must fence tenant mapping revocation while a
	// verifier transaction holds the authority lock.
	held, err := verifier.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Rollback() }()
	if err = held.QueryRowContext(ctx, "SELECT devplane_checkpoint_lock_client($1::uuid,$2,$3,$4)", run, "fixture-owner", string(intent.ID), hex.EncodeToString(nextPin[:])).Scan(&expiry); err != nil || !expiry.Valid {
		t.Fatal("mapping fence", err)
	}
	shortMap, cancelMap := context.WithTimeout(ctx, 150*time.Millisecond)
	_, err = db.ExecContext(shortMap, "DELETE FROM devplane_checkpoint_service_tenants WHERE login_role='checkpoint_rpc_verifier'")
	cancelMap()
	if err == nil {
		t.Fatal("mapping revoked through held fence")
	}
	if err = held.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "DELETE FROM devplane_checkpoint_service_tenants WHERE login_role='checkpoint_rpc_verifier'"); err != nil {
		t.Fatal(err)
	}
	if code, _, err := hostSend(&unpinned, request); err != nil || code != 409 {
		t.Fatal("mapping revocation", code, err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO devplane_checkpoint_service_tenants(login_role,login_oid,organization_id) SELECT rolname,oid,'a0000000-0000-4000-8000-000000000001'::uuid FROM pg_roles WHERE rolname='checkpoint_rpc_verifier'"); err != nil {
		t.Fatal(err)
	}
	if code, _, err := hostSend(&unpinned, request); err != nil || code != 200 {
		t.Fatal("restored mapping", code, err)
	}
	// Disabling login invalidates the existing pooled session's authority too.
	if _, err = db.ExecContext(ctx, "ALTER ROLE checkpoint_rpc_verifier NOLOGIN"); err != nil {
		t.Fatal(err)
	}
	if code, _, err := hostSend(&unpinned, request); err != nil || code != 409 {
		t.Fatal("disabled verifier login", code, err)
	}
	if _, err = db.ExecContext(ctx, "ALTER ROLE checkpoint_rpc_verifier LOGIN"); err != nil {
		t.Fatal(err)
	}
	stopHost()
	select {
	case err = <-hostDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(12 * time.Second):
		t.Fatal("host failed shutdown")
	}
	// Replace the privileged login, not just its password. Mapping removal
	// denies the old already-authenticated connection even after LOGIN is on.
	for _, q := range []string{
		"CREATE ROLE checkpoint_rpc_rotated LOGIN INHERIT PASSWORD 'fixture-only'",
		"GRANT devplane_checkpoint_verifier TO checkpoint_rpc_rotated",
		"BEGIN; DELETE FROM devplane_checkpoint_service_tenants WHERE login_role='checkpoint_rpc_verifier'; INSERT INTO devplane_checkpoint_service_tenants(login_role,login_oid,organization_id) SELECT rolname,oid,'a0000000-0000-4000-8000-000000000001'::uuid FROM pg_roles WHERE rolname='checkpoint_rpc_rotated'; COMMIT;",
	} {
		if _, err = db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	rotated := open("checkpoint_rpc_rotated")
	if err = checkpointHostDB(ctx, rotated); err != nil {
		t.Fatal("rotated login preflight", err)
	}
	if err = verifier.QueryRowContext(ctx, "SELECT public.devplane_checkpoint_lock_client($1::uuid,$2,$3,$4)", run, "fixture-owner", string(intent.ID), hex.EncodeToString(nextPin[:])).Scan(&expiry); err != nil || expiry.Valid {
		t.Fatal("old login still authorized", err)
	}
	rotatedHandler := newRegistryCheckpointVerifierHandler(rotated)
	rotatedServer := httptest.NewUnstartedServer(rotatedHandler)
	rotatedServer.TLS = &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	rotatedServer.StartTLS()
	defer rotatedServer.Close()
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	transport := rotatedServer.Client().Transport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	transport.TLSClientConfig.Certificates = []tls.Certificate{unpinned}
	resp, err := (&http.Client{Transport: transport, Timeout: 6 * time.Second}).Post(rotatedServer.URL+checkpointVerifierPath, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	response, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || string(response) != "{\"replay\":true}\n" {
		t.Fatal("rotated verifier login", resp.StatusCode, err)
	}
	// Restore only the disposable fixture mapping for existing final issuer
	// revocation assertion; production rotation is never performed here.
	if _, err = db.ExecContext(ctx, "INSERT INTO devplane_checkpoint_service_tenants(login_role,login_oid,organization_id) SELECT rolname,oid,'a0000000-0000-4000-8000-000000000001'::uuid FROM pg_roles WHERE rolname='checkpoint_rpc_verifier'"); err != nil {
		t.Fatal(err)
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
