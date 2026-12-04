//go:build linux

package db

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
	"golang.org/x/sys/unix"
)

// ReadHostCgroupReceipt returns only a previously issued, complete receipt.
// The caller supplies controller-pinned assignment and signer policy, not
// workload-provided trust. It does not sign, relaunch, repair partial
// journals, refresh observation time, or perform a completion transaction.
// A stale or ambiguous record requires independent reconciliation.
func ReadHostCgroupReceipt(ctx context.Context, journal string, x TrustedDispatchAssignment, terminal rp.RemoteCIReceipt, policy HostQuiescencePolicy) (HostQuiescenceReceipt, error) {
	var zero HostQuiescenceReceipt
	deny := errors.New("complete authenticated host journal unavailable")
	if ctx.Err() != nil || !filepath.IsAbs(journal) || x.WorkerID == "" || x.ReservationID == "" || x.Generation == 0 || !commandDigestValid(x.CommandSHA256) || x.Receipt.VerifyObservation(x.Policy) != nil || terminal.VerifyObservation(x.Policy) != nil {
		return zero, deny
	}
	a, t := x.Receipt.Record, terminal.Record
	if a.State != rp.CIStateAssigned || a.WorkerID != x.WorkerID || a.HeadSHA != x.HeadSHA || t.State != rp.CIStateTerminal || t.WorkerID != a.WorkerID || t.Repository != a.Repository || t.HeadSHA != a.HeadSHA || t.PipelineID != a.PipelineID || t.RunID != a.RunID || t.JobID != a.JobID || t.AttemptID != a.AttemptID || !t.QueuedAt.Equal(a.QueuedAt) || !t.AssignedAt.Equal(a.AssignedAt) || t.ExitCode == nil || t.StartedAt.IsZero() || (t.Outcome != rp.CIOutcomePassed && t.Outcome != rp.CIOutcomeTestsFailed) {
		return zero, deny
	}
	identity, _ := json.Marshal([]string{x.WorkerID, x.ReservationID})
	id := "dispatch-" + assignmentHash(identity)
	root, e := unix.Open(journal, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return zero, deny
	}
	defer unix.Close(root)
	privateDir := func(fd int) bool {
		var st unix.Stat_t
		return unix.Fstat(fd, &st) == nil && st.Mode&unix.S_IFMT == unix.S_IFDIR && st.Mode&07777 == 0700 && st.Uid == uint32(os.Geteuid())
	}
	if !privateDir(root) {
		return zero, deny
	}
	dir, e := unix.Openat(root, id, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return zero, deny
	}
	defer unix.Close(dir)
	if !privateDir(dir) {
		return zero, deny
	}
	read := func(name string) ([]byte, error) {
		fd, e := unix.Openat(dir, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if e != nil {
			return nil, deny
		}
		f := os.NewFile(uintptr(fd), name)
		defer f.Close()
		var st unix.Stat_t
		if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&07777 != 0600 || st.Uid != uint32(os.Geteuid()) || st.Nlink != 1 || st.Size <= 0 || st.Size > 65536 {
			return nil, deny
		}
		b, e := io.ReadAll(io.LimitReader(f, 65537))
		if e != nil || int64(len(b)) != st.Size {
			return nil, deny
		}
		return b, nil
	}
	decode := func(raw []byte, dst any) bool {
		if json.Unmarshal(raw, dst) != nil {
			return false
		}
		canonical, e := json.Marshal(dst)
		return e == nil && bytes.Equal(raw, canonical)
	}
	receiptRaw, e := read("receipt.json")
	if e != nil {
		return zero, deny
	}
	var receipt HostQuiescenceReceipt
	if !decode(receiptRaw, &receipt) || verifyHostQuiescence(x.WorkerID, x.ReservationID, x.Generation, x.CommandSHA256, x.Policy, terminal, policy, receipt, time.Now().UTC()) != nil {
		return zero, deny
	}
	evidenceRaw, e := read("evidence.json")
	if e != nil || assignmentHash(evidenceRaw) != receipt.Record.HostEvidenceSHA256 {
		return zero, deny
	}
	var evidence struct {
		Worker, Reservation, Command, Terminal, Cgroup, Assignment, BootID string
		Generation, Device, Inode                                          uint64
		Exit                                                               int
		ObservedAt                                                         time.Time
		Retired                                                            bool
	}
	assignmentRaw, e := json.Marshal(x.Receipt)
	if e != nil {
		return zero, deny
	}
	if !decode(evidenceRaw, &evidence) || !evidence.Retired || evidence.Worker != x.WorkerID || evidence.Reservation != x.ReservationID || evidence.Command != x.CommandSHA256 || evidence.Terminal != receipt.Record.TerminalSHA256 || evidence.Cgroup != id || evidence.Assignment != assignmentHash(assignmentRaw) || evidence.Generation != x.Generation || evidence.Inode == 0 || evidence.BootID == "" || evidence.Exit != *t.ExitCode || !evidence.ObservedAt.Equal(receipt.Record.ObservedAt) {
		return zero, deny
	}
	bindingRaw, e := read("binding.json")
	if e != nil {
		return zero, deny
	}
	var binding struct {
		Worker, Reservation, Command, Cgroup, Assignment, BootID string
		Generation, Device, Inode                                uint64
	}
	if !decode(bindingRaw, &binding) || binding.Worker != evidence.Worker || binding.Reservation != evidence.Reservation || binding.Command != evidence.Command || binding.Cgroup != evidence.Cgroup || binding.Assignment != evidence.Assignment || binding.BootID != evidence.BootID || binding.Generation != evidence.Generation || binding.Device != evidence.Device || binding.Inode != evidence.Inode || ctx.Err() != nil {
		return zero, deny
	}
	return receipt, nil
}
