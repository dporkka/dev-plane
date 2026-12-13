package repoprotocol

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSecurityScanEvidenceBindsSignedArtifactAndTrustedInputs(t *testing.T) {
	receipt, ciPolicy := testRemoteCI(t)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ciPolicy.PublicKey = pub
	d := strings.Repeat("a", 64)
	expected := SecurityScanInputs{Repository: receipt.Record.Repository, HeadSHA: receipt.Record.HeadSHA, TreeSHA: strings.Repeat("b", 40), Scanner: "osv-scanner", ExecutableSHA256: d, DatabaseSHA256: d, PolicySHA256: d, ConfigSHA256: d, InputSHA256: d}
	report := []byte("synthetic report")
	reportSum := sha256.Sum256(report)
	manifest := SecurityScanManifest{Version: 1, Inputs: expected, ReportSHA256: hex.EncodeToString(reportSum[:])}
	encode := func(m SecurityScanManifest) []byte {
		b, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	signed := func(b []byte) RemoteCIReceipt {
		r := receipt.Record
		s := sha256.Sum256(b)
		r.Artifacts = []CIArtifact{{Name: SecurityScanManifestName, SHA256: hex.EncodeToString(s[:]), SizeBytes: int64(len(b))}}
		out, e := SignRemoteCIReceipt(r, ciPolicy.SignerKeyID, priv)
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	raw := encode(manifest)
	valid := signed(raw)
	now := receipt.Record.FinishedAt.Add(time.Minute)
	policy := SecurityScanPolicy{CI: ciPolicy, Inputs: expected, MaxAge: time.Hour}
	if err := VerifySecurityScanEvidence(valid, raw, report, policy, now); err != nil {
		t.Fatal(err)
	}
	t.Run("tenant scope requires signed tenant", func(t *testing.T) {
		if VerifyTenantSecurityScanEvidence(valid, raw, report, policy, now) == nil {
			t.Fatal("legacy unscoped receipt accepted for tenant reuse")
		}
		scoped := manifest
		scoped.Inputs.TenantID = "tenant-a"
		pinned := policy
		pinned.Inputs.TenantID = "tenant-a"
		if VerifyTenantSecurityScanEvidence(valid, raw, report, pinned, now) == nil {
			t.Fatal("signed unscoped manifest accepted with valid tenant pin")
		}
		b := encode(scoped)
		r := signed(b)
		p := policy
		p.Inputs = scoped.Inputs
		if err := VerifyTenantSecurityScanEvidence(r, b, report, p, now); err != nil {
			t.Fatal(err)
		}
		p.Inputs.TenantID = "tenant-b"
		if VerifyTenantSecurityScanEvidence(r, b, report, p, now) == nil {
			t.Fatal("cross-tenant signed receipt accepted")
		}
		p.Inputs = scoped.Inputs
		p.Inputs.PolicySHA256 = strings.Repeat("f", 64)
		if VerifyTenantSecurityScanEvidence(r, b, report, p, now) == nil {
			t.Fatal("changed execution policy accepted")
		}
	})
	for _, tc := range []struct {
		name   string
		change func(*SecurityScanPolicy, *SecurityScanManifest)
	}{
		{"stale tree", func(p *SecurityScanPolicy, _ *SecurityScanManifest) { p.Inputs.TreeSHA = strings.Repeat("c", 40) }},
		{"different database", func(p *SecurityScanPolicy, _ *SecurityScanManifest) {
			p.Inputs.DatabaseSHA256 = strings.Repeat("c", 64)
		}},
		{"different executable", func(p *SecurityScanPolicy, _ *SecurityScanManifest) {
			p.Inputs.ExecutableSHA256 = strings.Repeat("c", 64)
		}},
		{"different config", func(p *SecurityScanPolicy, _ *SecurityScanManifest) { p.Inputs.ConfigSHA256 = strings.Repeat("c", 64) }},
		{"superseded attempt", func(p *SecurityScanPolicy, _ *SecurityScanManifest) { p.CI.AttemptID = "new" }},
		{"missing input digest", func(p *SecurityScanPolicy, m *SecurityScanManifest) {
			m.Inputs.InputSHA256 = ""
			p.Inputs.InputSHA256 = ""
		}},
		{"different repo", func(p *SecurityScanPolicy, m *SecurityScanManifest) {
			m.Inputs.Repository = "other/repo"
			p.Inputs.Repository = "other/repo"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, m := policy, manifest
			tc.change(&p, &m)
			b := encode(m)
			if VerifySecurityScanEvidence(signed(b), b, report, p, now) == nil {
				t.Fatal("untrusted scan evidence accepted")
			}
		})
	}
	if VerifySecurityScanEvidence(valid, append(raw, ' '), report, policy, now) == nil {
		t.Fatal("mutated manifest accepted")
	}
	if VerifySecurityScanEvidence(valid, raw, []byte("different report"), policy, now) == nil {
		t.Fatal("mutated report accepted")
	}
	if VerifySecurityScanEvidence(valid, raw, report, policy, now.Add(time.Hour)) == nil {
		t.Fatal("stale scan accepted")
	}
	if VerifySecurityScanEvidence(valid, raw, report, policy, receipt.Record.StartedAt) == nil {
		t.Fatal("future scan accepted")
	}
}

func TestSecurityCacheIdentityRequiresTenantAndExactInputs(t *testing.T) {
	d := strings.Repeat("a", 64)
	p := SecurityScanInputs{Repository: "dporkka/dev-plane", HeadSHA: strings.Repeat("b", 40), TreeSHA: strings.Repeat("c", 40), Scanner: "osv-scanner", ExecutableSHA256: d, DatabaseSHA256: d, PolicySHA256: d, ConfigSHA256: d, InputSHA256: d, TenantID: "tenant-a"}
	key, e := SecurityScanCacheKey(p)
	if e != nil {
		t.Fatal(e)
	}
	again, e := SecurityScanCacheKey(p)
	if e != nil || key != again {
		t.Fatal("unstable key")
	}
	for _, change := range []func(*SecurityScanInputs){func(x *SecurityScanInputs) { x.TenantID = "tenant-b" }, func(x *SecurityScanInputs) { x.DatabaseSHA256 = strings.Repeat("e", 64) }, func(x *SecurityScanInputs) { x.PolicySHA256 = strings.Repeat("f", 64) }, func(x *SecurityScanInputs) { x.HeadSHA = strings.Repeat("d", 40) }} {
		q := p
		change(&q)
		other, e := SecurityScanCacheKey(q)
		if e != nil || other == key {
			t.Fatal("changed input reused cache key", e)
		}
	}
	p.TenantID = ""
	if _, e := SecurityScanCacheKey(p); e == nil {
		t.Fatal("missing tenant admitted")
	}
}

func TestSecurityCacheRejectsInvalidUTF8Identity(t *testing.T) {
	d := strings.Repeat("a", 64)
	p := SecurityScanInputs{TenantID: "tenant\xff", Repository: "dporkka/dev-plane", HeadSHA: strings.Repeat("b", 40), TreeSHA: strings.Repeat("c", 40), Scanner: "osv-scanner", ExecutableSHA256: d, DatabaseSHA256: d, PolicySHA256: d, ConfigSHA256: d, InputSHA256: d}
	if _, err := SecurityScanCacheKey(p); err == nil {
		t.Fatal("noncanonical tenant identity accepted")
	}
}
