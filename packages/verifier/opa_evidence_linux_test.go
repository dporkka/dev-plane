//go:build linux

package verifier

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/repoprotocol"
	"github.com/ai-dev-control-plane/securityscan"
)

func TestVerifyOPAAllowEvidence(t *testing.T) {
	for _, tc := range []string{"allow", "signed deny", "signed wrong query", "signed duplicate value", "wrong policy bytes", "wrong input bytes", "wrong database", "wrong scanner", "unscoped lease", "unscoped worker", "unscoped tenant", "changed report", "stale", "generic receipt", "oversized report"} {
		t.Run(tc, func(t *testing.T) {
			a, q, ci := remoteCISetup(t)
			a.Policy.Purpose = repoprotocol.SecurityScanReceiptPurpose
			hash := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
			policyBytes := []byte("package devplane.security\nimport rego.v1\ndefault allow := true\n")
			inputBytes := []byte(`{"reviewed":true}`)
			snapshot, e := securityscan.SnapshotSHA256([]securityscan.SnapshotFile{{Path: "policy.rego", Data: policyBytes}, {Path: "input.json", Data: inputBytes}})
			if e != nil {
				t.Fatal(e)
			}
			d := strings.Repeat("a", 64)
			p := repoprotocol.SecurityScanPolicy{CI: a.Policy, Inputs: repoprotocol.SecurityScanInputs{TenantID: "tenant-a", Repository: ci.record.Repository, HeadSHA: q.HeadSHA, TreeSHA: strings.Repeat("b", 40), Scanner: "opa", ExecutableSHA256: d, DatabaseSHA256: hash(nil), PolicySHA256: d, ConfigSHA256: hash(policyBytes), InputSHA256: snapshot}, MaxAge: time.Minute, LeaseID: "lease-7", WorkerID: ci.record.WorkerID}
			report := []byte(`{"result":[{"expressions":[{"value":true,"text":"data.devplane.security.allow","location":{"row":1,"col":1}}]}]}`)
			now := ci.record.FinishedAt.Add(time.Second)
			switch tc {
			case "signed deny":
				report = []byte(strings.Replace(string(report), "true", "false", 1))
			case "signed wrong query":
				report = []byte(strings.Replace(string(report), "data.devplane.security.allow", "data.other", 1))
			case "signed duplicate value":
				report = []byte(strings.Replace(string(report), `"value":true`, `"value":false,"value":true`, 1))
			case "wrong database":
				p.Inputs.DatabaseSHA256 = d
			case "wrong scanner":
				p.Inputs.Scanner = "other"
			case "unscoped lease":
				p.LeaseID = ""
			case "unscoped worker":
				p.WorkerID = ""
			case "unscoped tenant":
				p.Inputs.TenantID = ""
			case "oversized report":
				report = append(report, []byte(strings.Repeat(" ", 65536))...)
			case "stale":
				now = now.Add(time.Hour)
			case "generic receipt":
				p.CI.Purpose = ""
			}
			manifest, e := json.Marshal(repoprotocol.SecurityScanManifest{Version: 1, LeaseID: p.LeaseID, Inputs: p.Inputs, ReportSHA256: hash(report)})
			if e != nil {
				t.Fatal(e)
			}
			ci.record.Artifacts = []repoprotocol.CIArtifact{{Name: repoprotocol.SecurityScanManifestName, SHA256: hash(manifest), SizeBytes: int64(len(manifest))}}
			receipt, e := repoprotocol.SignSecurityScanCIReceipt(ci.record, a.Policy.SignerKeyID, a.PrivateKey)
			if tc == "generic receipt" {
				receipt, e = repoprotocol.SignRemoteCIReceipt(ci.record, a.Policy.SignerKeyID, a.PrivateKey)
			}
			if e != nil {
				t.Fatal(e)
			}
			switch tc {
			case "wrong policy bytes":
				policyBytes = append(policyBytes, ' ')
			case "wrong input bytes":
				inputBytes = append(inputBytes, ' ')
			case "changed report":
				report = append(report, ' ')
			}
			e = VerifyOPAAllowEvidence(receipt, manifest, report, policyBytes, inputBytes, p, now)
			if (e == nil) != (tc == "allow") {
				t.Fatalf("unexpected evidence result: %v", e)
			}
		})
	}
}

func TestVerifyOPAActualExecutionEvidence(t *testing.T) {
	exe := os.Getenv("DEVPLANE_OPA_TEST_BINARY")
	if exe == "" {
		t.Skip("requires authenticated pinned OPA fixture")
	}
	hash := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
	rego := []byte("package devplane.security\nimport rego.v1\ndefault allow := false\nallow if { input.reviewed == true }\n")
	c, e := securityscan.NewHostScannerCatalog([]securityscan.HostScannerEntry{{Name: "opa", License: "Apache-2.0", ExecutablePath: exe, ExecutableSHA256: "5a3fe2aee94c370a5cdf59acca2101e2a48ae17d2cf911d45f0af6cdd3fe4e6a", ProvenanceSHA256: "33425e39b5b165afbad4d6bc5af85c232a7fb9129c7c7f53492a52625a54ed15", Args: []string{"eval", "--strict-builtin-errors", "--format", "json", "--data", "/input/policy.rego", "--input", "/input/input.json", "data.devplane.security.allow"}, Timeout: 10 * time.Second}})
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		input string
		allow bool
	}{{`{"reviewed":true}`, true}, {`{"reviewed":false}`, false}} {
		t.Run(tc.input, func(t *testing.T) {
			input := []byte(tc.input)
			catalog, e := c.PolicySHA256("opa")
			if e != nil {
				t.Fatal(e)
			}
			snap, e := securityscan.SnapshotSHA256([]securityscan.SnapshotFile{{Path: "policy.rego", Data: rego}, {Path: "input.json", Data: input}})
			if e != nil {
				t.Fatal(e)
			}
			r, e := c.EvaluateOPAPolicy(context.Background(), securityscan.OPAPolicyPin{PolicySHA256: hash(rego), InputSHA256: hash(input)}, rego, input)
			if e != nil || r.Allow != tc.allow || r.Execution.ExitCode != 0 || r.Execution.PolicySHA256 != catalog || r.Execution.SnapshotSHA256 != snap {
				t.Fatalf("actual execution mismatch: %v", e)
			}
			// A synthetic signer and exact-attempt CI record qualify consumption, not
			// production CI provenance. No operational signer or service is contacted.
			a, q, ci := remoteCISetup(t)
			a.Policy.Purpose = repoprotocol.SecurityScanReceiptPurpose
			p := repoprotocol.SecurityScanPolicy{CI: a.Policy, Inputs: repoprotocol.SecurityScanInputs{TenantID: "tenant-a", Repository: ci.record.Repository, HeadSHA: q.HeadSHA, TreeSHA: strings.Repeat("b", 40), Scanner: "opa", ExecutableSHA256: r.Execution.ExecutableSHA256, DatabaseSHA256: hash(nil), PolicySHA256: catalog, ConfigSHA256: hash(rego), InputSHA256: snap}, MaxAge: time.Minute, LeaseID: "lease-7", WorkerID: ci.record.WorkerID}
			manifest, e := json.Marshal(repoprotocol.SecurityScanManifest{Version: 1, LeaseID: p.LeaseID, Inputs: p.Inputs, ReportSHA256: hash(r.Execution.Report)})
			if e != nil {
				t.Fatal(e)
			}
			ci.record.Artifacts = []repoprotocol.CIArtifact{{Name: repoprotocol.SecurityScanManifestName, SHA256: hash(manifest), SizeBytes: int64(len(manifest))}}
			receipt, e := repoprotocol.SignSecurityScanCIReceipt(ci.record, a.Policy.SignerKeyID, a.PrivateKey)
			if e != nil {
				t.Fatal(e)
			}
			e = VerifyOPAAllowEvidence(receipt, manifest, r.Execution.Report, rego, input, p, ci.record.FinishedAt.Add(time.Second))
			if (e == nil) != tc.allow {
				t.Fatalf("unexpected actual evidence result: %v", e)
			}
		})
	}
}
