package verifier

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
	v "github.com/ai-dev-control-plane/verification"
)

// Internal only: measurements originate from the controller-owned cgroup and
// filesystem observation, never from a job result or externally supplied JSON.
type rustResourceObservation struct {
	elapsedMillis        uint64
	cpuUsec              uint64
	peakMemoryBytes      uint64
	targetAllocatedBytes uint64
}

func metricField(text, key string) (uint64, error) {
	found := false
	var result uint64
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != key {
			continue
		}
		if found || len(fields) != 2 {
			return 0, fmt.Errorf("duplicate or malformed cgroup field %s", key)
		}
		value, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0, err
		}
		found = true
		result = value
	}
	if !found {
		return 0, fmt.Errorf("missing cgroup field %s", key)
	}
	return result, nil
}

func readRustCgroupCompletion(read func(string) (string, error), baselineCPU uint64, elapsed time.Duration, allocated uint64) (rustResourceObservation, error) {
	if elapsed < time.Millisecond || allocated == 0 {
		return rustResourceObservation{}, fmt.Errorf("incomplete timing or target allocation")
	}
	events, err := read("cgroup.events")
	if err != nil {
		return rustResourceObservation{}, err
	}
	populated, err := metricField(events, "populated")
	if err != nil || populated != 0 {
		return rustResourceObservation{}, fmt.Errorf("cgroup still populated or population unavailable")
	}
	cpu, err := read("cpu.stat")
	if err != nil {
		return rustResourceObservation{}, err
	}
	end, err := metricField(cpu, "usage_usec")
	if err != nil || end <= baselineCPU {
		return rustResourceObservation{}, fmt.Errorf("invalid cgroup CPU delta")
	}
	raw, err := read("memory.peak")
	if err != nil {
		return rustResourceObservation{}, err
	}
	peak, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil || peak == 0 {
		return rustResourceObservation{}, fmt.Errorf("invalid cgroup memory peak")
	}
	return rustResourceObservation{uint64(elapsed.Milliseconds()), end - baselineCPU, peak, allocated}, nil
}

// ControllerRustArtifactStore is a trusted durable-store operation. It must
// atomically persist exact bytes at the supplied digest, verify any existing
// object before returning success, and never accept a job-supplied success.
// Storage implementations are supplied by the controller, not agents.
type ControllerRustArtifactStore func(context.Context, rp.CIArtifact, []byte) error

func (l ControllerCILedger) completeRustResource(ctx context.Context, q RemoteCIQuery, worker, lease string, exit int, tree string, contract v.Contract, env v.RustBuildEnvironment, artifact v.Artifact, obs rustResourceObservation, store ControllerRustArtifactStore) error {
	if exit != 0 || store == nil {
		return fmt.Errorf("successful observed exit and durable artifact store required")
	}
	current, err := l.FetchAttempt(ctx, q)
	if err != nil {
		return err
	}
	if current.State != rp.CIStateRunning || current.WorkerID != worker {
		return ErrCIExecutionLifecycle
	}
	// Refuse foreign leases before external storage. Finish repeats the predicate
	// atomically, so racing completions cannot overwrite the durable ledger.
	r, err := l.identity(q)
	if err != nil {
		return err
	}
	hash, err := leaseDigest(lease)
	if err != nil {
		return err
	}
	args := append(identityArgs(r), worker, hash)
	var count int
	if err = l.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ci_execution_attempts WHERE `+identityPredicate(0)+` AND worker_id=$9 AND lease_hash=$10 AND state='running'`, args...).Scan(&count); err != nil || count != 1 {
		return ErrCIExecutionLifecycle
	}
	expected, err := contract.Digest()
	if err != nil {
		return err
	}
	if artifact.Evidence.ContractHash != expected || artifact.Evidence.RunnerIdentity != worker ||
		artifact.Evidence.StartedAt.Before(current.StartedAt) || artifact.Evidence.CompletedAt.After(time.Now().UTC()) {
		return fmt.Errorf("artifact does not match controller contract, worker or execution interval")
	}
	binding, err := artifact.RustReceiptBinding()
	if err != nil {
		return err
	}
	digest, err := env.Digest()
	if err != nil {
		return err
	}
	receipt := v.RustResourceReceipt{EvidenceSHA256: binding, Complete: true, TreeHash: tree, EnvironmentDigest: digest, ExitCode: exit,
		ElapsedMillis: obs.elapsedMillis, CPUUsec: obs.cpuUsec, PeakCgroupMemoryBytes: obs.peakMemoryBytes, TargetAllocatedBytes: obs.targetAllocatedBytes}
	ok, reason, err := artifact.FreshForRust(tree, env, receipt)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("resource artifact rejected: %s", reason)
	}
	raw, err := json.Marshal(RustResourceBundle{Artifact: artifact, Receipt: receipt})
	if err != nil {
		return err
	}
	if len(raw) > maxBundleBytes {
		return fmt.Errorf("resource bundle too large")
	}
	sum := sha256.Sum256(raw)
	item := rp.CIArtifact{Name: RustResourceArtifactName, SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(raw))}
	if err = store(ctx, item, raw); err != nil {
		return err
	}
	// A race may leave an unreferenced content-addressed object, not a verdict.
	return l.FinishWithRustArtifact(ctx, q, worker, lease, exit, item)
}
