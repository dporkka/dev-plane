package verifier

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ai-dev-control-plane/db"
	rp "github.com/ai-dev-control-plane/repoprotocol"
)

func TestControllerAtomicRustArtifactCompletion(t *testing.T) {
	ctx := context.Background()
	dsn := "file:" + filepath.Join(t.TempDir(), "artifact.db")
	if v := os.Getenv("DEVPLANE_RUST_ARTIFACT_TEST_POSTGRES"); v != "" {
		u, err := url.Parse(v)
		if err != nil || u.Scheme != "postgres" || u.Hostname() != "127.0.0.1" || u.Port() == "" ||
			u.User == nil || u.User.String() != "fixture" || u.Path != "/devplane_rust_artifact_test" ||
			u.RawQuery != "sslmode=disable" || u.Fragment != "" {
			t.Fatal("disposable loopback PostgreSQL fixture required")
		}
		dsn = v
	}
	database, err := db.New(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if database.Driver == "postgres" {
		var tables int
		if err := database.QueryRow("SELECT COUNT(*) FROM pg_tables WHERE schemaname='public'").Scan(&tables); err != nil || tables != 0 {
			t.Fatal("fixture database must be empty")
		}
	}

	if err = database.RunMigrations("../db/migrations"); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	policy := rp.RemoteCIPolicy{Provider: "dev-plane-ci", Repository: "fixture", DefinitionSHA256: strings.Repeat("d", 64), SignerKeyID: "fixture", PublicKey: pub, PipelineID: "p", RunID: "r", JobID: "j", AttemptID: "a1"}
	q := RemoteCIQuery{HeadSHA: strings.Repeat("a", 40), PipelineID: "p", RunID: "r", JobID: "j", AttemptID: "a1"}
	l := ControllerCILedger{DB: database.DB, Policy: policy}
	payload := []byte("controller-collected resource fixture")
	sum := sha256.Sum256(payload)
	art := rp.CIArtifact{Name: "rust-resource-evidence.json", SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(payload))}
	if err = l.Enqueue(ctx, q); err != nil {
		t.Fatal(err)
	}
	lease, err := l.Assign(ctx, q, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if err = l.FinishWithRustArtifact(ctx, q, "worker", lease, 0, art); err == nil {
		t.Fatal("finished before running")
	}
	if err = l.Start(ctx, q, "worker", lease); err != nil {
		t.Fatal(err)
	}
	if err = l.FinishWithRustArtifact(ctx, q, "worker", lease, 1, art); err == nil {
		t.Fatal("failed process accepted as successful artifact")
	}
	invalid := art
	invalid.Name = "other.json"
	if err = l.FinishWithRustArtifact(ctx, q, "worker", lease, 0, invalid); err == nil {
		t.Fatal("wrong artifact accepted")
	}
	invalid = art
	invalid.SHA256 = strings.Repeat("z", 64)
	if err = l.FinishWithRustArtifact(ctx, q, "worker", lease, 0, invalid); err == nil {
		t.Fatal("invalid digest accepted")
	}
	invalid = art
	invalid.SizeBytes = 0
	if err = l.FinishWithRustArtifact(ctx, q, "worker", lease, 0, invalid); err == nil {
		t.Fatal("zero length accepted")
	}
	if err = l.FinishWithRustArtifact(ctx, q, "worker", strings.Repeat("0", 64), 0, art); err == nil {
		t.Fatal("wrong lease accepted")
	}
	if err = l.FinishWithRustArtifact(ctx, q, "other", lease, 0, art); err == nil {
		t.Fatal("wrong worker accepted")
	}
	r, err := l.FetchAttempt(ctx, q)
	if err != nil || r.State != rp.CIStateRunning || len(r.Artifacts) != 0 {
		t.Fatalf("invalid completion changed state: %+v %v", r, err)
	}
	if err = l.FinishWithRustArtifact(ctx, q, "worker", lease, 0, art); err != nil {
		t.Fatal(err)
	}
	if err = l.FinishWithRustArtifact(ctx, q, "worker", lease, 0, art); err == nil {
		t.Fatal("replayed artifact completion")
	}
	if err = l.Finish(ctx, q, "worker", lease, 1); err == nil {
		t.Fatal("overwrote terminal artifact")
	}
	signer := RemoteCIAttestor{Source: l, Policy: policy, PrivateKey: priv}
	signed, err := signer.Attest(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if err = signed.Verify(q.HeadSHA, policy); err != nil {
		t.Fatal(err)
	}
	if len(signed.Record.Artifacts) != 1 || signed.Record.Artifacts[0] != art {
		t.Fatalf("artifact missing: %+v", signed.Record.Artifacts)
	}
	policy.AttemptID = "a2"
	if signed.Verify(q.HeadSHA, policy) == nil {
		t.Fatal("old signed success accepted")
	}
	if err = database.RunMigrationsDown("../db/migrations"); err == nil {
		t.Fatal("rollback lost durable artifact")
	}
	r, err = l.FetchAttempt(ctx, q)
	if err != nil || len(r.Artifacts) != 1 || r.Artifacts[0] != art {
		t.Fatalf("artifact lost after rollback: %+v %v", r, err)
	}
}
