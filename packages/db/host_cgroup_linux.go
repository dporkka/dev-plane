//go:build linux

package db

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
	"golang.org/x/sys/unix"
)

// HostCgroupIssuer is an opt-in trusted allocator component, NOT a worker
// endpoint. The allocator must exclusively control parent and journal, deny
// workload access to cgroup migration, the signer, journal and service manager,
// and establish the command/run association before calling Run. Same-UID
// cooperative tests do not prove adversarial containment. No automatic retry,
// crash recovery, killing, privileged setup or production wiring is provided.
type HostCgroupIssuer struct {
	mu              sync.Mutex
	parent, journal string
	bootID          string
	worker, keyID   string
	key             ed25519.PrivateKey
	parentFD        *os.File
}
type HostCgroupExecution struct {
	issuer                  *HostCgroupIssuer
	id, reservation, digest string
	generation              uint64
	group                   *os.File
	dev, inode              uint64
	exit                    int
	exited, retired         bool
	policy                  rp.RemoteCIPolicy
	assigned                rp.RemoteCIRecord
	assignmentDigest        string
}

func NewHostCgroupIssuer(parent, journal, worker, keyID string, key ed25519.PrivateKey) (*HostCgroupIssuer, error) {
	if !filepath.IsAbs(parent) || !filepath.IsAbs(journal) || worker == "" || keyID == "" || len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid host allocator configuration")
	}
	p, e := os.Open(parent)
	if e != nil {
		return nil, e
	}
	var fs unix.Statfs_t
	if e = unix.Fstatfs(int(p.Fd()), &fs); e != nil || fs.Type != unix.CGROUP2_SUPER_MAGIC {
		p.Close()
		return nil, errors.New("not cgroup v2")
	}
	pi, e := p.Stat()
	if e != nil || !pi.IsDir() {
		p.Close()
		return nil, errors.New("invalid cgroup parent")
	}
	j, e := os.Lstat(journal)
	if e != nil || !j.IsDir() || j.Mode().Perm() != 0700 {
		p.Close()
		return nil, errors.New("private durable journal required")
	}
	boot, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if e != nil || strings.TrimSpace(string(boot)) == "" {
		p.Close()
		return nil, errors.New("host boot identity unavailable")
	}
	return &HostCgroupIssuer{parent: parent, journal: journal, bootID: strings.TrimSpace(string(boot)), worker: worker, keyID: keyID, key: append(ed25519.PrivateKey(nil), key...), parentFD: p}, nil
}
func (i *HostCgroupIssuer) Close() {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.parentFD != nil {
		i.parentFD.Close()
		i.parentFD = nil
	}
	clear(i.key)
}

func durableHostFile(dir, name string, raw []byte) error {
	f, e := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	if _, e = f.Write(raw); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return syncHostDir(dir)
}
func syncHostDir(dir string) error {
	f, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}

// Run claims a single-use reservation before launch and places the process
// directly into its dedicated cgroup using clone3/CLONE_INTO_CGROUP. A failure
// leaves an unresolved tombstone; never restart or auto-redeem. cmd is supplied
// by the trusted allocator, not an untrusted request. Caller must verify the
// command envelope and isolate the workload's UID/authority independently.
func (i *HostCgroupIssuer) Run(ctx context.Context, x TrustedDispatchAssignment, cmd *exec.Cmd) (*HostCgroupExecution, error) {
	i.mu.Lock()
	reservation, generation, digest := x.ReservationID, x.Generation, x.CommandSHA256
	if x.WorkerID != i.worker || validateTrustedDispatchAssignment(x, i.worker, reservation, generation, digest, time.Now().UTC()) != nil {
		i.mu.Unlock()
		return nil, errors.New("unverified launch assignment")
	}
	x.Policy.PublicKey = append(ed25519.PublicKey(nil), x.Policy.PublicKey...)
	assignmentRaw, e := json.Marshal(x.Receipt)
	if e != nil {
		i.mu.Unlock()
		return nil, e
	}
	if i.parentFD == nil || ctx.Err() != nil || reservation == "" || generation == 0 || !commandDigestValid(digest) || cmd == nil || cmd.SysProcAttr != nil || cmd.Process != nil {
		i.mu.Unlock()
		return nil, errors.New("host launch unavailable")
	}
	identity, _ := json.Marshal([]string{i.worker, reservation})
	id := "dispatch-" + assignmentHash(identity)
	dir := filepath.Join(i.journal, id)
	if e := os.Mkdir(dir, 0700); e != nil {
		i.mu.Unlock()
		return nil, fmt.Errorf("reservation already claimed or journal unavailable: %w", e)
	}
	if e := syncHostDir(i.journal); e != nil {
		i.mu.Unlock()
		return nil, e
	}
	if e := unix.Mkdirat(int(i.parentFD.Fd()), id, 0700); e != nil {
		i.mu.Unlock()
		return nil, e
	}
	fd, e := unix.Openat(int(i.parentFD.Fd()), id, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		i.mu.Unlock()
		return nil, e
	}
	group := os.NewFile(uintptr(fd), id)
	var st unix.Stat_t
	if e = unix.Fstat(fd, &st); e != nil {
		group.Close()
		i.mu.Unlock()
		return nil, e
	}
	run := &HostCgroupExecution{issuer: i, id: id, reservation: reservation, digest: digest, generation: generation, group: group, dev: uint64(st.Dev), inode: st.Ino, policy: x.Policy, assigned: x.Receipt.Record, assignmentDigest: assignmentHash(assignmentRaw)}
	binding, e := json.Marshal(struct {
		Worker, Reservation, Command, Cgroup, Assignment, BootID string
		Generation, Device, Inode                                uint64
	}{i.worker, reservation, digest, id, run.assignmentDigest, i.bootID, generation, run.dev, run.inode})
	if e != nil {
		group.Close()
		i.mu.Unlock()
		return nil, e
	}
	if e = durableHostFile(dir, "binding.json", binding); e != nil {
		group.Close()
		i.mu.Unlock()
		return nil, e
	}
	empty, e := run.empty()
	if e != nil || !empty {
		group.Close()
		i.mu.Unlock()
		return nil, errors.New("new cgroup not empty")
	}
	if ctx.Err() != nil {
		group.Close()
		i.mu.Unlock()
		return nil, ctx.Err()
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{UseCgroupFD: true, CgroupFD: fd}
	if cmd.Env == nil {
		cmd.Env = []string{}
	}
	if e = cmd.Start(); e != nil {
		group.Close()
		i.mu.Unlock()
		return nil, e
	}
	i.mu.Unlock()
	e = cmd.Wait()
	if ctx.Err() != nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() < 0 {
		group.Close()
		return nil, errors.New("ambiguous process outcome")
	}
	if e != nil {
		var exit *exec.ExitError
		if !errors.As(e, &exit) {
			group.Close()
			return nil, e
		}
	}
	i.mu.Lock()
	run.exit = cmd.ProcessState.ExitCode()
	run.exited = true
	i.mu.Unlock()
	return run, nil
}
func (r *HostCgroupExecution) empty() (bool, error) {
	fd, e := unix.Openat(int(r.group.Fd()), "cgroup.events", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return false, e
	}
	f := os.NewFile(uintptr(fd), "cgroup.events")
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil || len(b) > 4096 {
		return false, errors.New("invalid cgroup events")
	}
	found := false
	empty := false
	for _, line := range strings.Split(string(b), "\n") {
		v := strings.Fields(line)
		if len(v) > 0 && v[0] == "populated" {
			if found || len(v) != 2 || (v[1] != "0" && v[1] != "1") {
				return false, errors.New("invalid population observation")
			}
			found = true
			empty = v[1] == "0"
		}
	}
	if !found {
		return false, errors.New("missing population observation")
	}
	return empty, nil
}

// RetireAndSign refuses a live descendant even when the direct child exited.
// A successful kernel rmdir is additionally required; retired identity and
// evidence are persisted before signing. No path-based PID inference.
func (r *HostCgroupExecution) RetireAndSign(terminal rp.RemoteCIReceipt) (HostQuiescenceReceipt, error) {
	var zero HostQuiescenceReceipt
	i := r.issuer
	i.mu.Lock()
	defer i.mu.Unlock()
	deny := errors.New("host quiescence not established")
	now := time.Now().UTC()
	ciPolicy := r.policy
	if i.parentFD == nil || !r.exited || r.retired || len(i.key) != ed25519.PrivateKeySize || i.keyID == ciPolicy.SignerKeyID || i.key.Public().(ed25519.PublicKey).Equal(ciPolicy.PublicKey) || terminal.VerifyObservation(ciPolicy) != nil {
		return zero, deny
	}
	t := terminal.Record
	o := r.assigned
	if t.WorkerID != i.worker || t.Repository != o.Repository || t.HeadSHA != o.HeadSHA || t.PipelineID != o.PipelineID || t.RunID != o.RunID || t.JobID != o.JobID || t.AttemptID != o.AttemptID || !t.QueuedAt.Equal(o.QueuedAt) || !t.AssignedAt.Equal(o.AssignedAt) || t.State != rp.CIStateTerminal || t.ExitCode == nil || *t.ExitCode != r.exit || t.StartedAt.IsZero() || t.FinishedAt.After(now) || t.FinishedAt.Before(now.Add(-5*time.Minute)) || (t.Outcome != rp.CIOutcomePassed && t.Outcome != rp.CIOutcomeTestsFailed) {
		return zero, deny
	}
	raw, e := json.Marshal(terminal)
	if e != nil {
		return zero, e
	}
	empty, e := r.empty()
	if e != nil || !empty {
		return zero, deny
	}
	var st unix.Stat_t
	if e = unix.Fstatat(int(i.parentFD.Fd()), r.id, &st, unix.AT_SYMLINK_NOFOLLOW); e != nil || uint64(st.Dev) != r.dev || st.Ino != r.inode {
		return zero, deny
	}
	// Kernel rejects removal while tasks/descendant cgroups remain.
	if e = unix.Unlinkat(int(i.parentFD.Fd()), r.id, unix.AT_REMOVEDIR); e != nil {
		return zero, e
	}
	r.retired = true
	r.group.Close()
	now = time.Now().UTC()
	evidence, e := json.Marshal(struct {
		Worker, Reservation, Command, Terminal, Cgroup, Assignment, BootID string
		Generation, Device, Inode                                          uint64
		Exit                                                               int
		ObservedAt                                                         time.Time
		Retired                                                            bool
	}{i.worker, r.reservation, r.digest, assignmentHash(raw), r.id, r.assignmentDigest, i.bootID, r.generation, r.dev, r.inode, r.exit, now, true})
	if e != nil {
		return zero, e
	}
	if e = durableHostFile(filepath.Join(i.journal, r.id), "evidence.json", evidence); e != nil {
		return zero, e
	}
	receipt := HostQuiescenceReceipt{KeyID: i.keyID, Record: HostQuiescenceRecord{Version: 1, WorkerID: i.worker, ReservationID: r.reservation, Generation: r.generation, CommandSHA256: r.digest, TerminalSHA256: assignmentHash(raw), HostEvidenceSHA256: assignmentHash(evidence), ObservedAt: now}}
	msg, e := hostQuiescenceMessage(receipt)
	if e != nil {
		return zero, e
	}
	receipt.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(i.key, msg))
	receiptRaw, e := json.Marshal(receipt)
	if e != nil {
		return zero, e
	}
	if e = durableHostFile(filepath.Join(i.journal, r.id), "receipt.json", receiptRaw); e != nil {
		return zero, e
	}
	return receipt, nil
}
