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
