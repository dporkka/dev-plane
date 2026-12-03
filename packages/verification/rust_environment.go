// Rust verification environment adapter. It does not issue cache actions,
// grant admission, or authenticate runner-supplied measurements.
package verification

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const RustEnvironmentVersion = 1

// RustResourceBudget must originate from trusted policy, not the task or receipt.
type RustResourceBudget struct {
	ElapsedMillis         uint64 `json:"elapsed_millis"`
	CPUUsec               uint64 `json:"cpu_usec"`
	PeakCgroupMemoryBytes uint64 `json:"peak_cgroup_memory_bytes"`
	TargetAllocatedBytes  uint64 `json:"target_allocated_bytes"`
}

func (b RustResourceBudget) validate() error {
	if b.ElapsedMillis == 0 || b.CPUUsec == 0 || b.PeakCgroupMemoryBytes == 0 || b.TargetAllocatedBytes == 0 {
		return fmt.Errorf("complete positive Rust resource budget required")
	}
	return nil
}

// RustBuildEnvironment supplies the existing Evidence.EnvironmentDigest.
// A trusted runner must hash the actual compiler, Cargo, codegen backend,
// linker, native toolchain and effective execution environment. For LLVM the
// backend hash binds its actual implementation (including embedded LLVM).
// The runner environment hash covers other effective inputs, including
// configuration, build scripts' environment, job count and target layout.
// Do not place credentials or secret values in this record.
type RustBuildEnvironment struct {
	Version                 int                `json:"version"`
	ToolchainSHA256         string             `json:"toolchain_sha256"`
	CargoSHA256             string             `json:"cargo_sha256"`
	Backend                 string             `json:"backend"`
	BackendSHA256           string             `json:"backend_sha256"`
	LinkerSHA256            string             `json:"linker_sha256"`
	NativeToolsSHA256       string             `json:"native_tools_sha256"`
	LockSHA256              string             `json:"lock_sha256"`
	RunnerEnvironmentSHA256 string             `json:"runner_environment_sha256"`
	Target                  string             `json:"target"`
	Profile                 string             `json:"profile"`
	DefaultFeatures         bool               `json:"default_features"`
	Features                []string           `json:"features"`
	RustFlags               []string           `json:"rustflags"`
	Budget                  RustResourceBudget `json:"budget"`
}

func exactHex(value string, size int) bool {
	if len(value) != size || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validRustLabel(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\x00\r\n\t ")
}

// Digest is an environment identity only; the existing verification contract
// and candidate tree still bind source identity and required checks.
func (e RustBuildEnvironment) Digest() (string, error) {
	if e.Version != RustEnvironmentVersion {
		return "", fmt.Errorf("unsupported Rust environment version %d", e.Version)
	}
	if e.Backend != "llvm" && e.Backend != "cranelift" {
		return "", fmt.Errorf("unsupported Rust backend %q", e.Backend)
	}
	for _, field := range []struct{ name, value string }{
		{"toolchain", e.ToolchainSHA256}, {"cargo", e.CargoSHA256}, {"backend", e.BackendSHA256},
		{"linker", e.LinkerSHA256}, {"native tools", e.NativeToolsSHA256}, {"lockfile", e.LockSHA256},
		{"runner environment", e.RunnerEnvironmentSHA256},
	} {
		if !exactHex(field.value, 64) {
			return "", fmt.Errorf("invalid Rust %s SHA-256", field.name)
		}
	}
	if !validRustLabel(e.Target) || !validRustLabel(e.Profile) {
		return "", fmt.Errorf("Rust target and profile are required")
	}
	if err := e.Budget.validate(); err != nil {
		return "", err
	}
	e.Features = append([]string{}, e.Features...)
	sort.Strings(e.Features)
	for i, feature := range e.Features {
		if !validRustLabel(feature) || (i > 0 && e.Features[i-1] == feature) {
			return "", fmt.Errorf("invalid or duplicate Rust feature %q", feature)
		}
	}
	// Flags are ordered arguments; never sort them. Canonicalize nil and empty.
	e.RustFlags = append([]string{}, e.RustFlags...)
	for _, flag := range e.RustFlags {
		if flag == "" || strings.ContainsRune(flag, 0) {
			return "", fmt.Errorf("invalid Rust flag argument")
		}
	}
	encoded, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write([]byte("dev-plane/rust-verification-environment/v1\x00"))
	h.Write(encoded)
	return hex.EncodeToString(h.Sum(nil)), nil
}

// RustResourceReceipt must be emitted by an authenticated, admitted runner for
// the same check execution as the evidence. It is not itself authentication.
// Process RSS is NOT a valid substitute for aggregate cgroup memory peak.
type RustResourceReceipt struct {
	EvidenceSHA256        string `json:"evidence_sha256"`
	Complete              bool   `json:"complete"`
	TreeHash              string `json:"tree_hash"`
	EnvironmentDigest     string `json:"environment_digest"`
	ExitCode              int    `json:"exit_code"`
	ElapsedMillis         uint64 `json:"elapsed_millis"`
	CPUUsec               uint64 `json:"cpu_usec"`
	PeakCgroupMemoryBytes uint64 `json:"peak_cgroup_memory_bytes"`
	TargetAllocatedBytes  uint64 `json:"target_allocated_bytes"`
}

// RustReceiptBinding binds the resource receipt to the entire validated existing
// verification artifact (including contract, runner, results and timestamps).
// It is a content binding, not an authentication credential or cache action ID.
func (a Artifact) RustReceiptBinding() (string, error) {
	if err := a.Validate(); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(a)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write([]byte("dev-plane/rust-resource-receipt-binding/v1\x00"))
	h.Write(encoded)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (a Artifact) FreshForRust(treeHash string, environment RustBuildEnvironment, receipt RustResourceReceipt) (bool, string, error) {
	digest, err := environment.Digest()
	if err != nil {
		return false, "", err
	}
	if !exactHex(treeHash, 40) && !exactHex(treeHash, 64) {
		return false, "", fmt.Errorf("invalid candidate tree hash")
	}
	fresh, reason, err := a.FreshFor(treeHash, digest)
	if err != nil || !fresh {
		return fresh, reason, err
	}
	binding, err := a.RustReceiptBinding()
	if err != nil {
		return false, "", err
	}
	if receipt.EvidenceSHA256 != binding {
		return false, "Rust receipt verification binding mismatch", nil
	}
	if !receipt.Complete || receipt.ExitCode != 0 {
		return false, "Rust execution incomplete or failed", nil
	}
	if receipt.TreeHash != treeHash || receipt.EnvironmentDigest != digest {
		return false, "Rust receipt identity mismatch", nil
	}
	for _, metric := range []struct {
		name            string
		observed, limit uint64
	}{
		{"elapsed", receipt.ElapsedMillis, environment.Budget.ElapsedMillis},
		{"CPU", receipt.CPUUsec, environment.Budget.CPUUsec},
		{"aggregate memory", receipt.PeakCgroupMemoryBytes, environment.Budget.PeakCgroupMemoryBytes},
		{"target allocation", receipt.TargetAllocatedBytes, environment.Budget.TargetAllocatedBytes},
	} {
		if metric.observed == 0 {
			return false, fmt.Sprintf("Rust %s measurement missing", metric.name), nil
		}
		if metric.observed > metric.limit {
			return false, fmt.Sprintf("Rust %s budget exceeded", metric.name), nil
		}
	}
	return true, "", nil
}
