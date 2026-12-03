package verifier

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	rp "github.com/ai-dev-control-plane/repoprotocol"
	v "github.com/ai-dev-control-plane/verification"
	"strings"
	"testing"
	"time"
)

func TestAttemptBoundRustReceipt(t *testing.T) {
	h := strings.Repeat("a", 64)
	tree := strings.Repeat("b", 40)
	head := strings.Repeat("c", 40)
	env := v.RustBuildEnvironment{Version: 1, ToolchainSHA256: h, CargoSHA256: h, Backend: "llvm", BackendSHA256: h, LinkerSHA256: h, NativeToolsSHA256: h, LockSHA256: h, RunnerEnvironmentSHA256: h, Target: "x86_64-unknown-linux-gnu", Profile: "test", Budget: v.RustResourceBudget{ElapsedMillis: 5000, CPUUsec: 5000000, PeakCgroupMemoryBytes: 1000000, TargetAllocatedBytes: 1000000}}
	digest, err := env.Digest()
	if err != nil {
		t.Fatal(err)
	}
	start := time.Unix(100, 0)
	contract := v.Contract{Version: v.ContractVersion, Checks: []v.Check{{ID: "test", Command: "cargo test --locked", Required: true}}}
	ev, err := v.NewEvidence(v.EvidenceInput{TreeHash: tree, Contract: contract, EnvironmentDigest: digest, RunnerIdentity: "worker-1", StartedAt: start.Add(time.Second), CompletedAt: start.Add(2 * time.Second), Checks: []v.CheckResult{{ID: "test", Passed: true}}})
	if err != nil {
		t.Fatal(err)
	}
	artifact := v.Artifact{Version: v.ArtifactVersion, Contract: contract, Evidence: ev}
	binding, err := artifact.RustReceiptBinding()
	if err != nil {
		t.Fatal(err)
	}
	receipt := v.RustResourceReceipt{EvidenceSHA256: binding, Complete: true, TreeHash: tree, EnvironmentDigest: digest, ElapsedMillis: 1000, CPUUsec: 100000, PeakCgroupMemoryBytes: 100000, TargetAllocatedBytes: 10000}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	record := rp.RemoteCIRecord{Version: 1, Provider: "dev-plane-ci", Repository: "fixture", HeadSHA: head, PipelineID: "p", DefinitionSHA256: h, RunID: "r", JobID: "j", AttemptID: "a1", WorkerID: "worker-1", State: rp.CIStateTerminal, Outcome: rp.CIOutcomePassed, ExitCode: &zero, QueuedAt: start.Add(-time.Second), AssignedAt: start, StartedAt: start, FinishedAt: start.Add(3 * time.Second)}
	policy := rp.RemoteCIPolicy{Provider: record.Provider, Repository: record.Repository, DefinitionSHA256: h, SignerKeyID: "fixture", PublicKey: pub, PipelineID: "p", RunID: "r", JobID: "j", AttemptID: "a1"}
	signed := func(a v.Artifact, r v.RustResourceReceipt, rec rp.RemoteCIRecord) ([]byte, rp.RemoteCIReceipt) {
		t.Helper()
		raw, err := json.Marshal(RustResourceBundle{Artifact: a, Receipt: r})
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(raw)
		rec.Artifacts = []rp.CIArtifact{{Name: RustResourceArtifactName, SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(raw))}}
		s, err := rp.SignRemoteCIReceipt(rec, "fixture", priv)
		if err != nil {
			t.Fatal(err)
		}
		return raw, s
	}
	raw, sig := signed(artifact, receipt, record)
	if err := VerifyRustResourceReceipt(head, tree, contract, env, raw, sig, policy); err != nil {
		t.Fatal(err)
	}
	t.Run("weaker signed contract", func(t *testing.T) {
		weak := v.Contract{Version: v.ContractVersion, Checks: []v.Check{{ID: "test", Command: "true", Required: true}}}
		a := artifact
		a.Contract = weak
		a.Evidence.ContractHash, err = weak.Digest()
		if err != nil {
			t.Fatal(err)
		}
		r := receipt
		r.EvidenceSHA256, err = a.RustReceiptBinding()
		if err != nil {
			t.Fatal(err)
		}
		b, s := signed(a, r, record)
		if VerifyRustResourceReceipt(head, tree, contract, env, b, s, policy) == nil {
			t.Fatal("weaker self-selected verification contract accepted")
		}
	})
	t.Run("tampered bytes", func(t *testing.T) {
		if VerifyRustResourceReceipt(head, tree, contract, env, append(append([]byte{}, raw...), ' '), sig, policy) == nil {
			t.Fatal("tampered accepted")
		}
	})
	t.Run("stale attempt", func(t *testing.T) {
		p := policy
		p.AttemptID = "a2"
		if VerifyRustResourceReceipt(head, tree, contract, env, raw, sig, p) == nil {
			t.Fatal("stale attempt accepted")
		}
	})
	t.Run("wrong commit", func(t *testing.T) {
		if VerifyRustResourceReceipt(strings.Repeat("d", 40), tree, contract, env, raw, sig, policy) == nil {
			t.Fatal("wrong head accepted")
		}
	})
	t.Run("wrong tree", func(t *testing.T) {
		if VerifyRustResourceReceipt(head, strings.Repeat("d", 40), contract, env, raw, sig, policy) == nil {
			t.Fatal("wrong tree accepted")
		}
	})
	t.Run("wrong backend", func(t *testing.T) {
		e := env
		e.Backend = "cranelift"
		if VerifyRustResourceReceipt(head, tree, contract, e, raw, sig, policy) == nil {
			t.Fatal("wrong backend accepted")
		}
	})
	t.Run("signed over budget", func(t *testing.T) {
		r := receipt
		r.PeakCgroupMemoryBytes = 2000000
		b, s := signed(artifact, r, record)
		if VerifyRustResourceReceipt(head, tree, contract, env, b, s, policy) == nil {
			t.Fatal("over budget accepted")
		}
	})
	t.Run("signed wrong worker", func(t *testing.T) {
		rec := record
		rec.WorkerID = "worker-2"
		b, s := signed(artifact, receipt, rec)
		if VerifyRustResourceReceipt(head, tree, contract, env, b, s, policy) == nil {
			t.Fatal("worker mismatch accepted")
		}
	})
	t.Run("signed wrong time", func(t *testing.T) {
		rec := record
		rec.StartedAt = start.Add(2500 * time.Millisecond)
		b, s := signed(artifact, receipt, rec)
		if VerifyRustResourceReceipt(head, tree, contract, env, b, s, policy) == nil {
			t.Fatal("time mismatch accepted")
		}
	})
	t.Run("missing artifact", func(t *testing.T) {
		rec := record
		s, err := rp.SignRemoteCIReceipt(rec, "fixture", priv)
		if err != nil {
			t.Fatal(err)
		}
		if VerifyRustResourceReceipt(head, tree, contract, env, raw, s, policy) == nil {
			t.Fatal("missing artifact accepted")
		}
	})
}
