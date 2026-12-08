package verifier

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/repoprotocol"
)

func TestPersistentSecurityCacheScopesAndRevalidates(t *testing.T) {
	a, q, ci := remoteCISetup(t)
	a.Policy.Purpose = repoprotocol.SecurityScanReceiptPurpose
	d := strings.Repeat("a", 64)
	p := repoprotocol.SecurityScanPolicy{CI: a.Policy, Inputs: repoprotocol.SecurityScanInputs{TenantID: "tenant-a", Repository: ci.record.Repository, HeadSHA: q.HeadSHA, TreeSHA: strings.Repeat("b", 40), Scanner: "gitleaks", ExecutableSHA256: d, DatabaseSHA256: d, PolicySHA256: d, ConfigSHA256: d, InputSHA256: d}, LeaseID: "lease-7", WorkerID: ci.record.WorkerID, MaxAge: time.Hour}
	report := []byte("normalized synthetic report")
	h := sha256.Sum256(report)
	raw, e := json.Marshal(repoprotocol.SecurityScanManifest{Version: 1, LeaseID: p.LeaseID, Inputs: p.Inputs, ReportSHA256: hex.EncodeToString(h[:])})
	if e != nil {
		t.Fatal(e)
	}
	mh := sha256.Sum256(raw)
	ci.record.Artifacts = []repoprotocol.CIArtifact{{Name: repoprotocol.SecurityScanManifestName, SHA256: hex.EncodeToString(mh[:]), SizeBytes: int64(len(raw))}}
	r, e := repoprotocol.SignSecurityScanCIReceipt(ci.record, a.Policy.SignerKeyID, a.PrivateKey)
	if e != nil {
		t.Fatal(e)
	}
	entry := SecurityCacheEntry{Receipt: r, Manifest: raw, Report: report}
	now := ci.record.FinishedAt.Add(time.Second)
	root := t.TempDir()
	if e := os.Chmod(root, 0700); e != nil {
		t.Fatal(e)
	}
	cache, e := OpenSecurityScanCache(root, 1<<20, 2)
	if e != nil {
		t.Fatal(e)
	}
	tiny, e := OpenSecurityScanCache(root, 1, 1)
	if e != nil {
		t.Fatal(e)
	}
	if e = tiny.Put(entry, p, now); e == nil {
		t.Fatal("cache ignored byte budget")
	}
	if e = tiny.Close(); e != nil {
		t.Fatal(e)
	}
	if e = cache.Put(entry, p, now); e != nil {
		t.Fatal(e)
	}
	if e = cache.Close(); e != nil {
		t.Fatal(e)
	}
	cache, e = OpenSecurityScanCache(root, 1<<20, 2)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = cache.Close() }()
	result, e := cache.Get(p, now)
	if e != nil || string(result.Report) != string(report) {
		t.Fatal("durable cache read failed", e)
	}
	for _, mutate := range []func(*repoprotocol.SecurityScanPolicy){func(x *repoprotocol.SecurityScanPolicy) { x.Inputs.TenantID = "tenant-b" }, func(x *repoprotocol.SecurityScanPolicy) { x.CI.AttemptID = "new" }, func(x *repoprotocol.SecurityScanPolicy) { x.LeaseID = "new" }} {
		other := p
		mutate(&other)
		if _, e := cache.Get(other, now); e == nil {
			t.Fatal("cross-scope cache hit")
		}
	}
	if _, e := cache.Get(p, now.Add(2*time.Hour)); e == nil {
		t.Fatal("stale cache hit")
	}
	bad := entry
	bad.Report = []byte("tampered")
	if e := cache.Put(bad, p, now); e == nil {
		t.Fatal("tampered report accepted")
	}
	names, e := os.ReadDir(root)
	if e != nil || len(names) != 1 {
		t.Fatal("unexpected storage layout", e)
	}
	if e = os.WriteFile(filepath.Join(root, names[0].Name()), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := cache.Get(p, now); e == nil {
		t.Fatal("corrupt cache hit")
	}
}
