package verifier

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestRustCgroupSamplerIsAttemptBound(t *testing.T) {
	q := RemoteCIQuery{HeadSHA: strings.Repeat("a", 40), PipelineID: "p", RunID: "r", JobID: "j", AttemptID: "1"}
	lease := strings.Repeat("b", 64)
	hash, err := leaseDigest(lease)
	if err != nil {
		t.Fatal(err)
	}
	s := &RustCgroupSampler{query: q, worker: "w", leaseHash: hash, started: time.Now()}
	if !s.matches(q, "w", lease) {
		t.Fatal("same attempt rejected")
	}
	q2 := q
	q2.AttemptID = "2"
	if s.matches(q2, "w", lease) || s.matches(q, "other", lease) || s.matches(q, "w", strings.Repeat("c", 64)) {
		t.Fatal("unbound sampler accepted")
	}
}
func TestRustCgroupSamplerRejectsOrdinaryFilesystem(t *testing.T) {
	f, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if s, err := newRustCgroupSampler(f); err == nil {
		s.Close()
		t.Fatal("ordinary directory treated as a kernel cgroup")
	}
}
