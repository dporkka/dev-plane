package verifier

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	v "github.com/ai-dev-control-plane/verification"
	"golang.org/x/sys/unix"
)

// RustCgroupSampler is bound to an open, dedicated cgroup v2 directory.
// The controller must create it, keep it alive, deny job access to cgroup
// migration/metric reset, and start the sampler before dispatch. A same-UID
// job with writable cgroup control files is not an authenticated runner.
type RustCgroupSampler struct {
	query       RemoteCIQuery
	worker      string
	leaseHash   string
	dir         *os.File
	baselineCPU uint64
	started     time.Time
}

func (s *RustCgroupSampler) read(name string) (string, error) {
	fd, err := syscall.Openat(int(s.dir.Fd()), name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil {
		return "", err
	}
	if len(data) > 65536 {
		return "", fmt.Errorf("oversized cgroup metric")
	}
	return string(data), nil
}

// NewRustCgroupSampler duplicates a trusted controller-owned directory
// descriptor, rather than resolving a job-selected pathname.
func newRustCgroupSampler(dir *os.File) (*RustCgroupSampler, error) {
	if dir == nil {
		return nil, fmt.Errorf("cgroup directory required")
	}
	fd, err := unix.FcntlInt(dir.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	owned := os.NewFile(uintptr(fd), "controller-cgroup")
	var st syscall.Stat_t
	if err = syscall.Fstat(fd, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		owned.Close()
		return nil, fmt.Errorf("cgroup directory required")
	}
	var fs syscall.Statfs_t
	if err = syscall.Fstatfs(fd, &fs); err != nil || fs.Type != 0x63677270 {
		owned.Close()
		return nil, fmt.Errorf("not a cgroup v2 filesystem")
	}
	s := &RustCgroupSampler{dir: owned}
	fail := func(err error) (*RustCgroupSampler, error) { owned.Close(); return nil, err }
	events, err := s.read("cgroup.events")
	if err != nil {
		return fail(err)
	}
	populated, err := metricField(events, "populated")
	if err != nil || populated != 0 {
		return fail(fmt.Errorf("fresh unpopulated cgroup required"))
	}
	peak, err := s.read("memory.peak")
	if err != nil {
		return fail(err)
	}
	if strings.TrimSpace(peak) != "0" {
		return fail(fmt.Errorf("fresh cgroup memory peak required"))
	}
	cpu, err := s.read("cpu.stat")
	if err != nil {
		return fail(err)
	}
	s.baselineCPU, err = metricField(cpu, "usage_usec")
	if err != nil {
		return fail(err)
	}
	s.started = time.Now()
	return s, nil
}

// NewRustCgroupSampler is callable only by the trusted controller. Bind
// the fresh cgroup to the precise assigned attempt and its fencing token.
func (l ControllerCILedger) NewRustCgroupSampler(ctx context.Context, q RemoteCIQuery, worker, lease string, dir *os.File) (*RustCgroupSampler, error) {
	r, err := l.identity(q)
	if err != nil {
		return nil, err
	}
	hash, err := leaseDigest(lease)
	if err != nil || !validControllerWorker(worker) {
		return nil, ErrCIExecutionLifecycle
	}
	args := append(identityArgs(r), worker, hash)
	var count int
	if err = l.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ci_execution_attempts WHERE `+identityPredicate(0)+` AND worker_id=$9 AND lease_hash=$10 AND state='assigned'`, args...).Scan(&count); err != nil || count != 1 {
		return nil, ErrCIExecutionLifecycle
	}
	s, err := newRustCgroupSampler(dir)
	if err != nil {
		return nil, err
	}
	s.query = q
	s.worker = worker
	s.leaseHash = hash
	return s, nil
}
func (s *RustCgroupSampler) matches(q RemoteCIQuery, worker, lease string) bool {
	hash, err := leaseDigest(lease)
	return s != nil && err == nil && s.query == q && s.worker == worker && s.leaseHash == hash && !s.started.IsZero()
}
func (s *RustCgroupSampler) Close() error { return s.dir.Close() }

// CompleteRustCgroupAttempt is the controller-only completion boundary.
// The caller supplies independently observed target allocation and actual
// process exit, trusted contract and artifact, and a durable verified store.
// This API does not itself establish cgroup delegation or runner isolation.
func (l ControllerCILedger) CompleteRustCgroupAttempt(ctx context.Context, q RemoteCIQuery, worker, lease string, exit int, tree string, contract v.Contract, env v.RustBuildEnvironment, artifact v.Artifact, sampler *RustCgroupSampler, allocated uint64, store ControllerRustArtifactStore) error {
	if !sampler.matches(q, worker, lease) || sampler.dir == nil {
		return fmt.Errorf("controller-owned cgroup sampler required")
	}
	obs, err := readRustCgroupCompletion(sampler.read, sampler.baselineCPU, time.Since(sampler.started), allocated)
	if err != nil {
		return err
	}
	return l.completeRustResource(ctx, q, worker, lease, exit, tree, contract, env, artifact, obs, store)
}
