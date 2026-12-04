//go:build linux

package db

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

func TestHostCgroupIssuerReal(t *testing.T) {
	parent := os.Getenv("DEVPLANE_CGROUP_FIXTURE_PARENT")
	if parent == "" {
		t.Skip("dedicated delegated cgroup fixture required")
	}
	raw, e := os.ReadFile("/proc/self/cgroup")
	if e != nil {
		t.Fatal(e)
	}
	if parent != filepath.Join("/sys/fs/cgroup", strings.TrimSpace(strings.TrimPrefix(string(raw), "0::"))) || !strings.Contains(filepath.Base(parent), "devplane-cgroup-attestor-") {
		t.Fatal("not isolated fixture scope")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	x, key := signedAssignmentFixture(t)
	pub, hostKey, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	journal := t.TempDir()
	if e = os.Chmod(journal, 0700); e != nil {
		t.Fatal(e)
	}
	// Ordinary directories cannot masquerade as kernel containment.
	if _, e = NewHostCgroupIssuer(t.TempDir(), journal, x.WorkerID, "host-real", hostKey); e == nil {
		t.Fatal("non-cgroup accepted")
	}
	issuer, e := NewHostCgroupIssuer(parent, journal, x.WorkerID, "host-real", hostKey)
	if e != nil {
		t.Fatal(e)
	}
	defer issuer.Close()
	// Synthetic child deliberately survives its parent and creates a new session.
	cmd := exec.Command("/usr/bin/python3", "-c", "import subprocess; subprocess.Popen(['/usr/bin/sleep','3'], start_new_session=True, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)")
	run, e := issuer.Run(ctx, x, cmd)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = issuer.Run(ctx, x, exec.Command("/usr/bin/true")); e == nil {
		t.Fatal("reservation replay accepted")
	}
	r := x.Receipt.Record
	r.State = rp.CIStateTerminal
	r.Outcome = rp.CIOutcomePassed
	code := 0
	r.ExitCode = &code
	r.StartedAt = r.AssignedAt
	r.FinishedAt = time.Now().UTC()
	terminal, e := rp.SignRemoteCIReceipt(r, x.Policy.SignerKeyID, key)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = run.RetireAndSign(terminal); e == nil {
		t.Fatal("live detached descendant incorrectly attested")
	}
	t.Log("actual parent exited but cgroup still populated; receipt denied")
	if _, e = os.Stat(filepath.Join(journal, run.id, "evidence.json")); !os.IsNotExist(e) {
		t.Fatal("evidence persisted before quiescence")
	}
	// Keep the same exact execution identity until the real descendant exits.
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if empty, e := run.empty(); e == nil && empty {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	wrong := r
	wrong.AttemptID = "other"
	wrongReceipt, e := rp.SignRemoteCIReceipt(wrong, x.Policy.SignerKeyID, key)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = run.RetireAndSign(wrongReceipt); e == nil {
		t.Fatal("different signed attempt accepted")
	}
	wrong = r
	wrong.Outcome = rp.CIOutcomeTestsFailed
	exit := 1
	wrong.ExitCode = &exit
	wrongReceipt, e = rp.SignRemoteCIReceipt(wrong, x.Policy.SignerKeyID, key)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = run.RetireAndSign(wrongReceipt); e == nil {
		t.Fatal("incorrect exit accepted")
	}
	host, e := run.RetireAndSign(terminal)
	if e != nil {
		t.Fatal(e)
	}
	policy := HostQuiescencePolicy{WorkerID: x.WorkerID, KeyID: "host-real", PublicKey: pub}
	if e = verifyHostQuiescence(x.WorkerID, x.ReservationID, x.Generation, x.CommandSHA256, x.Policy, terminal, policy, host, time.Now().UTC()); e != nil {
		t.Fatal(e)
	}
	evidence, e := os.ReadFile(filepath.Join(journal, run.id, "evidence.json"))
	if e != nil || assignmentHash(evidence) != host.Record.HostEvidenceSHA256 {
		t.Fatal("durable evidence digest mismatch")
	}
	persisted, e := os.ReadFile(filepath.Join(journal, run.id, "receipt.json"))
	if e != nil {
		t.Fatal(e)
	}
	want, e := json.Marshal(host)
	if e != nil || string(want) != string(persisted) {
		t.Fatal("receipt not durably preserved")
	}
	if _, e = os.Stat(filepath.Join(parent, run.id)); !os.IsNotExist(e) {
		t.Fatal("retired cgroup still exists")
	}
	if _, e = run.RetireAndSign(terminal); e == nil {
		t.Fatal("duplicate receipt issued")
	}
	issuer.Close()
	restarted, e := NewHostCgroupIssuer(parent, journal, x.WorkerID, "host-real", hostKey)
	if e != nil {
		t.Fatal(e)
	}
	defer restarted.Close()
	if _, e = restarted.Run(ctx, x, exec.Command("/usr/bin/true")); e == nil {
		t.Fatal("restart replay accepted")
	}
	recovered, e := ReadHostCgroupReceipt(ctx, journal, x, terminal, policy)
	if e != nil || recovered != host {
		t.Fatalf("recovery: %v", e)
	}
	wrongPolicy := policy
	wrongPolicy.KeyID = "foreign"
	if _, e = ReadHostCgroupReceipt(ctx, journal, x, terminal, wrongPolicy); e == nil {
		t.Fatal("wrong key accepted")
	}
	wrongAssignment := x
	wrongAssignment.Generation++
	if _, e = ReadHostCgroupReceipt(ctx, journal, wrongAssignment, terminal, policy); e == nil {
		t.Fatal("wrong generation accepted")
	}
	for _, name := range []string{"binding.json", "evidence.json", "receipt.json"} {
		path := filepath.Join(journal, run.id, name)
		original, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, []byte("{}"), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = ReadHostCgroupReceipt(ctx, journal, x, terminal, policy); e == nil {
			t.Fatalf("tampered %s accepted", name)
		}
		if e = os.WriteFile(path, original, 0600); e != nil {
			t.Fatal(e)
		}
		if e = os.Rename(path, path+".original"); e != nil {
			t.Fatal(e)
		}
		if _, e = ReadHostCgroupReceipt(ctx, journal, x, terminal, policy); e == nil {
			t.Fatalf("missing %s accepted", name)
		}
		if e = os.Symlink(path+".original", path); e != nil {
			t.Fatal(e)
		}
		if _, e = ReadHostCgroupReceipt(ctx, journal, x, terminal, policy); e == nil {
			t.Fatalf("symlink %s accepted", name)
		}
		if e = os.Remove(path); e != nil {
			t.Fatal(e)
		}
		if e = os.Rename(path+".original", path); e != nil {
			t.Fatal(e)
		}
	}
	recovered, e = ReadHostCgroupReceipt(ctx, journal, x, terminal, policy)
	if e != nil || recovered != host {
		t.Fatal("exact recovery failed")
	}
	// The reader subprocess gets only public verification data; never a signing key or lease.
	x.LeaseToken = ""
	request, e := json.Marshal(struct {
		Journal    string
		Assignment TrustedDispatchAssignment
		Terminal   rp.RemoteCIReceipt
		Policy     HostQuiescencePolicy
		Expected   HostQuiescenceReceipt
	}{journal, x, terminal, policy, host})
	if e != nil {
		t.Fatal(e)
	}
	executable, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	reader := exec.CommandContext(ctx, executable, "-test.run=^TestHostReceiptRecoveryExternal$", "-test.v")
	reader.Env = []string{"DEVPLANE_HOST_READBACK_FIXTURE=1"}
	reader.Stdin = strings.NewReader(string(request))
	out, e := reader.CombinedOutput()
	if e != nil {
		t.Fatalf("separate readback: %v %s", e, out)
	}
	t.Log(string(out))
	t.Log("readback after issuer restart, tampered/missing/symlink files and foreign scope denied; original receipt unchanged")
	t.Log("actual descendant exit, cgroup retirement, signed receipt verification and durable restart replay denial passed")
}

// Optional real-kernel override for the existing PostgreSQL receipt lifecycle.
// The CI signer and reservation mapping remain synthetic. The host observation
// and signed evidence are generated by the real isolated cgroup issuer.
func kernelHostReceiptFixture(t *testing.T, x TrustedDispatchAssignment, ciKey ed25519.PrivateKey) (rp.RemoteCIReceipt, HostQuiescencePolicy, HostQuiescenceReceipt, bool) {
	t.Helper()
	parent := os.Getenv("DEVPLANE_CGROUP_FIXTURE_PARENT")
	if parent == "" {
		return rp.RemoteCIReceipt{}, HostQuiescencePolicy{}, HostQuiescenceReceipt{}, false
	}
	raw, e := os.ReadFile("/proc/self/cgroup")
	if e != nil {
		t.Fatal(e)
	}
	if parent != filepath.Join("/sys/fs/cgroup", strings.TrimSpace(strings.TrimPrefix(string(raw), "0::"))) || !strings.Contains(filepath.Base(parent), "devplane-cgroup-attestor-") {
		t.Fatal("not isolated fixture scope")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	journal := t.TempDir()
	if e = os.Chmod(journal, 0700); e != nil {
		t.Fatal(e)
	}
	issuer, e := NewHostCgroupIssuer(parent, journal, x.WorkerID, "kernel-host", key)
	if e != nil {
		t.Fatal(e)
	}
	defer issuer.Close()
	cmd := exec.CommandContext(ctx, "/usr/bin/true")
	run, e := issuer.Run(ctx, x, cmd)
	if e != nil {
		t.Fatal(e)
	}
	record := x.Receipt.Record
	record.State = rp.CIStateTerminal
	record.Outcome = rp.CIOutcomePassed
	code := 0
	record.ExitCode = &code
	record.StartedAt = record.AssignedAt
	record.FinishedAt = time.Now().UTC()
	terminal, e := rp.SignRemoteCIReceipt(record, x.Policy.SignerKeyID, ciKey)
	if e != nil {
		t.Fatal(e)
	}
	host, e := run.RetireAndSign(terminal)
	if e != nil {
		t.Fatal(e)
	}
	issuer.Close()
	policy := HostQuiescencePolicy{WorkerID: x.WorkerID, KeyID: "kernel-host", PublicKey: pub}
	recovered, e := ReadHostCgroupReceipt(ctx, journal, x, terminal, policy)
	if e != nil || recovered != host {
		t.Fatalf("recover before DB completion: %v", e)
	}
	return terminal, policy, recovered, true
}

func TestHostReceiptRecoveryExternal(t *testing.T) {
	if os.Getenv("DEVPLANE_HOST_READBACK_FIXTURE") != "1" {
		return
	}
	var req struct {
		Journal    string
		Assignment TrustedDispatchAssignment
		Terminal   rp.RemoteCIReceipt
		Policy     HostQuiescencePolicy
		Expected   HostQuiescenceReceipt
	}
	if e := json.NewDecoder(os.Stdin).Decode(&req); e != nil {
		t.Fatal(e)
	}
	if req.Assignment.LeaseToken != "" {
		t.Fatal("unexpected lease")
	}
	got, e := ReadHostCgroupReceipt(context.Background(), req.Journal, req.Assignment, req.Terminal, req.Policy)
	if e != nil || got != req.Expected {
		t.Fatalf("readback: %v", e)
	}
	t.Log("separate process public-key-only authenticated readback passed")
}
