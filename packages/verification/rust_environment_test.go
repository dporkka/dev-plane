package verification

import (
	"strings"
	"testing"
	"time"
)

func rustEnvFixture() RustBuildEnvironment {
	return RustBuildEnvironment{
		Version: 1, ToolchainSHA256: strings.Repeat("a", 64), CargoSHA256: strings.Repeat("b", 64),
		Backend: "llvm", BackendSHA256: strings.Repeat("c", 64), LinkerSHA256: strings.Repeat("d", 64),
		NativeToolsSHA256: strings.Repeat("e", 64), LockSHA256: strings.Repeat("f", 64),
		RunnerEnvironmentSHA256: strings.Repeat("1", 64),
		Target:                  "x86_64-unknown-linux-gnu", Profile: "test", DefaultFeatures: false,
		Features: []string{"sqlite", "tcp"}, RustFlags: []string{"-C", "link-arg=-fuse-ld=bfd"},
		Budget: RustResourceBudget{ElapsedMillis: 30000, CPUUsec: 60000000, PeakCgroupMemoryBytes: 512 << 20, TargetAllocatedBytes: 256 << 20},
	}
}

func TestRustEnvironmentDigestSeparatesBackendsAndBuildInputs(t *testing.T) {
	e := rustEnvFixture()
	original, err := e.Digest()
	if err != nil {
		t.Fatal(err)
	}
	mutations := []func(*RustBuildEnvironment){
		func(e *RustBuildEnvironment) { e.Backend = "cranelift" },
		func(e *RustBuildEnvironment) { e.BackendSHA256 = strings.Repeat("2", 64) },
		func(e *RustBuildEnvironment) { e.LinkerSHA256 = strings.Repeat("2", 64) },
		func(e *RustBuildEnvironment) { e.LockSHA256 = strings.Repeat("2", 64) },
		func(e *RustBuildEnvironment) { e.DefaultFeatures = true },
		func(e *RustBuildEnvironment) { e.Profile = "release" },
		func(e *RustBuildEnvironment) { e.RustFlags = []string{"-C", "link-arg=-fuse-ld=lld"} },
		func(e *RustBuildEnvironment) { e.RunnerEnvironmentSHA256 = strings.Repeat("2", 64) },
		func(e *RustBuildEnvironment) { e.Budget.ElapsedMillis++ },
	}
	for i, mutate := range mutations {
		other := rustEnvFixture()
		mutate(&other)
		actual, err := other.Digest()
		if err != nil || original == actual {
			t.Fatalf("mutation %d did not change digest: %v", i, err)
		}
	}
	e.Features = []string{"tcp", "sqlite"}
	reordered, err := e.Digest()
	if err != nil || reordered != original {
		t.Fatalf("feature ordering should be canonical: %v", err)
	}
}

func TestRustEnvironmentRejectsIncompleteOrUnsupportedInputs(t *testing.T) {
	mutations := []func(*RustBuildEnvironment){
		func(e *RustBuildEnvironment) { e.Version = 2 },
		func(e *RustBuildEnvironment) { e.Backend = "unknown" },
		func(e *RustBuildEnvironment) { e.BackendSHA256 = "" },
		func(e *RustBuildEnvironment) { e.LockSHA256 = "invalid" },
		func(e *RustBuildEnvironment) { e.Target = "" },
		func(e *RustBuildEnvironment) { e.Features = []string{"sqlite", "sqlite"} },
		func(e *RustBuildEnvironment) { e.Budget.PeakCgroupMemoryBytes = 0 },
	}
	for i, mutate := range mutations {
		e := rustEnvFixture()
		mutate(&e)
		if _, err := e.Digest(); err == nil {
			t.Fatalf("mutation %d accepted", i)
		}
	}
}

func TestRustArtifactReuseRequiresFreshIdentityAndCompleteWithinBudgetReceipt(t *testing.T) {
	e := rustEnvFixture()
	digest, err := e.Digest()
	if err != nil {
		t.Fatal(err)
	}
	tree := strings.Repeat("a", 40)
	contract := Contract{Version: ContractVersion, Checks: []Check{{ID: "test", Command: "cargo test --locked", Required: true}}}
	start := time.Unix(100, 0)
	evidence, err := NewEvidence(EvidenceInput{TreeHash: tree, Contract: contract, EnvironmentDigest: digest, RunnerIdentity: "worker", Checks: []CheckResult{{ID: "test", Passed: true, ExitCode: 0}}, StartedAt: start, CompletedAt: start.Add(time.Second)})
	if err != nil {
		t.Fatal(err)
	}
	artifact := Artifact{Version: ArtifactVersion, Contract: contract, Evidence: evidence}
	binding, err := artifact.RustReceiptBinding()
	if err != nil {
		t.Fatal(err)
	}
	receipt := RustResourceReceipt{EvidenceSHA256: binding, Complete: true, TreeHash: tree, EnvironmentDigest: digest, ElapsedMillis: 2000, CPUUsec: 3000000, PeakCgroupMemoryBytes: 128 << 20, TargetAllocatedBytes: 16 << 20}
	if ok, _, err := artifact.FreshForRust(tree, e, receipt); err != nil || !ok {
		t.Fatalf("valid receipt rejected: %v", err)
	}
	mutations := []func(*RustResourceReceipt){
		func(r *RustResourceReceipt) { r.ExitCode = 101 },
		func(r *RustResourceReceipt) { r.Complete = false },
		func(r *RustResourceReceipt) { r.EvidenceSHA256 = strings.Repeat("2", 64) },
		func(r *RustResourceReceipt) { r.PeakCgroupMemoryBytes = 0 },
		func(r *RustResourceReceipt) { r.PeakCgroupMemoryBytes = 1 << 30 },
		func(r *RustResourceReceipt) { r.ElapsedMillis = 30001 },
		func(r *RustResourceReceipt) { r.CPUUsec = 60000001 },
		func(r *RustResourceReceipt) { r.TargetAllocatedBytes = 257 << 20 },
		func(r *RustResourceReceipt) { r.EnvironmentDigest = strings.Repeat("2", 64) },
		func(r *RustResourceReceipt) { r.TreeHash = strings.Repeat("b", 40) },
	}
	for i, mutate := range mutations {
		other := receipt
		mutate(&other)
		if ok, _, _ := artifact.FreshForRust(tree, e, other); ok {
			t.Fatalf("invalid receipt %d accepted", i)
		}
	}
	otherExecution := artifact
	otherExecution.Evidence.RunnerIdentity = "other-worker"
	otherExecution.Evidence.CompletedAt = start.Add(2 * time.Second)
	if ok, _, _ := otherExecution.FreshForRust(tree, e, receipt); ok {
		t.Fatal("receipt from different verification execution accepted")
	}
	e.Backend = "cranelift"
	if ok, _, _ := artifact.FreshForRust(tree, e, receipt); ok {
		t.Fatal("LLVM evidence accepted for Cranelift")
	}
}
