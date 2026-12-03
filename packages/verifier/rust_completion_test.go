package verifier

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/db"
	rp "github.com/ai-dev-control-plane/repoprotocol"
	v "github.com/ai-dev-control-plane/verification"
)

func TestControllerRustCompletionBindsStoredBytes(t *testing.T) {
	ctx := context.Background()
	database, err := db.New("file:" + filepath.Join(t.TempDir(), "resource.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err = database.RunMigrations("../db/migrations"); err != nil {
		t.Fatal(err)
	}
	h := strings.Repeat("a", 64)
	head := strings.Repeat("b", 40)
	tree := strings.Repeat("c", 40)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	policy := rp.RemoteCIPolicy{Provider: "dev-plane-ci", Repository: "fixture", DefinitionSHA256: h, SignerKeyID: "key", PublicKey: pub, PipelineID: "p", RunID: "r", JobID: "j", AttemptID: "1"}
	q := RemoteCIQuery{HeadSHA: head, PipelineID: "p", RunID: "r", JobID: "j", AttemptID: "1"}
	l := ControllerCILedger{DB: database.DB, Policy: policy}
	if err = l.Enqueue(ctx, q); err != nil {
		t.Fatal(err)
	}
	lease, err := l.Assign(ctx, q, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Start(ctx, q, "worker", lease); err != nil {
		t.Fatal(err)
	}
	current, err := l.FetchAttempt(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	env := v.RustBuildEnvironment{Version: 1, ToolchainSHA256: h, CargoSHA256: h, Backend: "llvm", BackendSHA256: h, LinkerSHA256: h, NativeToolsSHA256: h, LockSHA256: h, RunnerEnvironmentSHA256: h, Target: "x86_64-unknown-linux-gnu", Profile: "test", Budget: v.RustResourceBudget{ElapsedMillis: 5000, CPUUsec: 5000000, PeakCgroupMemoryBytes: 1000000, TargetAllocatedBytes: 1000000}}
	digest, err := env.Digest()
	if err != nil {
		t.Fatal(err)
	}
	contract := v.Contract{Version: v.ContractVersion, Checks: []v.Check{{ID: "test", Command: "cargo test --locked", Required: true}}}
	evidence, err := v.NewEvidence(v.EvidenceInput{TreeHash: tree, Contract: contract, EnvironmentDigest: digest, RunnerIdentity: "worker", StartedAt: current.StartedAt, CompletedAt: current.StartedAt, Checks: []v.CheckResult{{ID: "test", Passed: true}}})
	if err != nil {
		t.Fatal(err)
	}
	artifact := v.Artifact{Version: v.ArtifactVersion, Contract: contract, Evidence: evidence}
	obs := rustResourceObservation{elapsedMillis: 1, cpuUsec: 10, peakMemoryBytes: 100, targetAllocatedBytes: 100}
	failedStore := func(context.Context, rp.CIArtifact, []byte) error { return errors.New("storage unavailable") }
	if err = l.completeRustResource(ctx, q, "worker", lease, 0, tree, contract, env, artifact, obs, failedStore); err == nil {
		t.Fatal("failed store completed")
	}
	state, err := l.FetchAttempt(ctx, q)
	if err != nil || state.State != rp.CIStateRunning {
		t.Fatal("failed store advanced attempt")
	}
	var stored []byte
	store := func(_ context.Context, a rp.CIArtifact, b []byte) error {
		sum := sha256.Sum256(b)
		if a.Name != RustResourceArtifactName || a.SHA256 != hex.EncodeToString(sum[:]) || a.SizeBytes != int64(len(b)) {
			return errors.New("incorrect digest")
		}
		stored = append([]byte(nil), b...)
		return nil
	}
	over := obs
	over.peakMemoryBytes = 2000000
	if err = l.completeRustResource(ctx, q, "worker", lease, 0, tree, contract, env, artifact, over, store); err == nil || len(stored) != 0 {
		t.Fatal("over-budget evidence persisted")
	}
	if err = l.completeRustResource(ctx, q, "worker", lease, 1, tree, contract, env, artifact, obs, store); err == nil || len(stored) != 0 {
		t.Fatal("failed process persisted")
	}
	if err = l.completeRustResource(ctx, q, "worker", lease, 0, tree, contract, env, artifact, obs, store); err != nil {
		t.Fatal(err)
	}
	signer := RemoteCIAttestor{Source: l, Policy: policy, PrivateKey: priv}
	signed, err := signer.Attest(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if err = VerifyRustResourceReceipt(head, tree, contract, env, stored, signed, policy); err != nil {
		t.Fatal(err)
	}
	if err = l.completeRustResource(ctx, q, "worker", lease, 0, tree, contract, env, artifact, obs, store); err == nil {
		t.Fatal("replay accepted")
	}
}

func TestCgroupMeasurementRejectsIncompleteObservation(t *testing.T) {
	values := map[string]string{"cgroup.events": "populated 0\nfrozen 0\n", "cpu.stat": "usage_usec 150\nuser_usec 90\n", "memory.peak": "4096\n"}
	read := func(name string) (string, error) {
		v, ok := values[name]
		if !ok {
			return "", errors.New("missing metric")
		}
		return v, nil
	}
	obs, err := readRustCgroupCompletion(read, 100, time.Millisecond, 8192)
	if err != nil || obs.cpuUsec != 50 || obs.peakMemoryBytes != 4096 || obs.targetAllocatedBytes != 8192 {
		t.Fatalf("incorrect observation %+v %v", obs, err)
	}
	for _, tc := range []struct{ name, key, value string }{
		{"populated", "cgroup.events", "populated 1\n"},
		{"missing population", "cgroup.events", "frozen 0\n"},
		{"duplicate population", "cgroup.events", "populated 0\npopulated 1\n"},
		{"cpu regressed", "cpu.stat", "usage_usec 99\n"},
		{"cpu zero", "cpu.stat", "usage_usec 100\n"},
		{"memory zero", "memory.peak", "0\n"},
		{"memory malformed", "memory.peak", "bad\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := values[tc.key]
			values[tc.key] = tc.value
			defer func() { values[tc.key] = old }()
			if _, err := readRustCgroupCompletion(read, 100, time.Millisecond, 8192); err == nil {
				t.Fatal("invalid observation accepted")
			}
		})
	}
}
