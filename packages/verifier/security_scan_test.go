package verifier

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/repoprotocol"
)

type scanObservationStub struct {
	observation SecurityScanObservation
	calls       int
}

func (s *scanObservationStub) FetchSecurityScan(_ context.Context, _ RemoteCIQuery) (SecurityScanObservation, error) {
	s.calls++
	return s.observation, nil
}

func TestSecurityAttestorBindsMeasuredHostAndCurrentLease(t *testing.T) {
	for _, tc := range []string{"valid", "wrong lease", "wrong worker", "changed snapshot", "changed policy", "wrong artifact", "expired lease", "signing after expiry", "expiry during observation", "expiry before return", "freshness during observation", "clock moves backward", "rollback before return", "freshness before return", "canceled at signing", "canceled at return", "public stale clock", "stale receipt", "failed verdict", "wrong attempt", "canceled"} {
		t.Run(tc, func(t *testing.T) {
			a, q, ci := remoteCISetup(t)
			a.Policy.Purpose = repoprotocol.SecurityScanReceiptPurpose
			d := strings.Repeat("a", 64)
			inputs := repoprotocol.SecurityScanInputs{TenantID: "tenant-a", Repository: ci.record.Repository, HeadSHA: q.HeadSHA, TreeSHA: strings.Repeat("b", 40), Scanner: "gitleaks", ExecutableSHA256: d, DatabaseSHA256: d, PolicySHA256: d, ConfigSHA256: d, InputSHA256: d}
			report := []byte("synthetic normalized clean report")
			hash := sha256.Sum256(report)
			manifest := repoprotocol.SecurityScanManifest{Version: 1, LeaseID: "lease-7", Inputs: inputs, ReportSHA256: hex.EncodeToString(hash[:])}
			raw, e := json.Marshal(manifest)
			if e != nil {
				t.Fatal(e)
			}
			mh := sha256.Sum256(raw)
			ci.record.Artifacts = []repoprotocol.CIArtifact{{Name: repoprotocol.SecurityScanManifestName, SHA256: hex.EncodeToString(mh[:]), SizeBytes: int64(len(raw))}}
			p := SecurityScanAttestationPolicy{Scan: repoprotocol.SecurityScanPolicy{CI: a.Policy, Inputs: inputs, MaxAge: time.Hour, LeaseID: "lease-7", WorkerID: ci.record.WorkerID}, LeaseID: "lease-7", WorkerID: ci.record.WorkerID, LeaseStart: ci.record.AssignedAt, LeaseExpiry: ci.record.FinishedAt.Add(time.Minute)}
			host := &scanObservationStub{observation: SecurityScanObservation{Query: q, LeaseID: p.LeaseID, WorkerID: p.WorkerID, Inputs: inputs, StartedAt: ci.record.StartedAt, FinishedAt: ci.record.FinishedAt, Report: report, PolicyPassed: true}}
			now := ci.record.FinishedAt.Add(time.Second)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch tc {
			case "wrong lease":
				host.observation.LeaseID = "other"
			case "wrong worker":
				host.observation.WorkerID = "other"
			case "changed snapshot":
				host.observation.Inputs.InputSHA256 = strings.Repeat("c", 64)
			case "changed policy":
				host.observation.Inputs.PolicySHA256 = strings.Repeat("c", 64)
			case "wrong artifact":
				ci.record.Artifacts[0].SHA256 = strings.Repeat("c", 64)
			case "expired lease":
				p.LeaseExpiry = ci.record.StartedAt
			case "signing after expiry":
				now = p.LeaseExpiry
			case "freshness during observation", "freshness before return":
				p.Scan.MaxAge = 2 * time.Second
			case "stale receipt":
				now = now.Add(2 * time.Hour)
			case "failed verdict":
				host.observation.PolicyPassed = false
			case "wrong attempt":
				host.observation.Query.AttemptID = "other"
			case "canceled":
				cancel()
			}
			clockCalls := 0
			clock := func() time.Time {
				clockCalls++
				if (tc == "expiry during observation" && clockCalls > 1) || (tc == "expiry before return" && clockCalls > 2) {
					return p.LeaseExpiry
				}
				if tc == "freshness during observation" && clockCalls > 1 {
					return now.Add(2 * time.Second)
				}
				if tc == "freshness before return" && clockCalls > 2 {
					return now.Add(2 * time.Second)
				}
				if (tc == "canceled at signing" && clockCalls == 2) || (tc == "canceled at return" && clockCalls == 3) {
					cancel()
				}
				if (tc == "clock moves backward" && clockCalls > 1) || (tc == "rollback before return" && clockCalls > 2) {
					return now.Add(-time.Nanosecond)
				}
				return now
			}
			if tc == "public stale clock" {
				r, m, e := a.AttestSecurityScan(ctx, q, host, p, now)
				if e == nil || e.Error() != "invalid lease or freshness policy" || host.calls != 0 || ci.called != 0 || r.Signature != "" || len(m) != 0 {
					t.Fatal("caller timestamp bypassed host clock")
				}
				return
			}
			receipt, actual, e := a.attestSecurityScan(ctx, q, host, p, clock)
			if tc != "valid" {
				if e == nil || receipt.Signature != "" || len(actual) != 0 {
					t.Fatal("untrusted observation attested")
				}
				switch tc {
				case "expiry during observation", "freshness during observation", "clock moves backward":
					if clockCalls != 2 || host.calls != 1 || ci.called != 1 || e.Error() != "lease or evidence expired during attestation" {
						t.Fatalf("wrong signing checkpoint: %d %v", clockCalls, e)
					}
				case "expiry before return", "freshness before return", "rollback before return":
					if clockCalls != 3 || host.calls != 1 || ci.called != 1 || e.Error() != "lease or evidence expired before receipt return" {
						t.Fatalf("wrong return checkpoint: %d %v", clockCalls, e)
					}
				case "canceled at signing", "canceled at return":
					if !errors.Is(e, context.Canceled) || host.calls != 1 || ci.called != 1 {
						t.Fatalf("wrong cancellation checkpoint: %v", e)
					}
					if (tc == "canceled at signing" && clockCalls != 2) || (tc == "canceled at return" && clockCalls != 3) {
						t.Fatal("wrong cancellation clock sample")
					}
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			if e = repoprotocol.VerifyTenantSecurityScanEvidence(receipt, actual, report, p.Scan, now); e != nil {
				t.Fatal(e)
			}
			generic, err := repoprotocol.SignRemoteCIReceipt(ci.record, a.Policy.SignerKeyID, a.PrivateKey)
			if err != nil {
				t.Fatal(err)
			}
			if repoprotocol.VerifyTenantSecurityScanEvidence(generic, actual, report, p.Scan, now) == nil {
				t.Fatal("generic receipt bypassed guarded signing")
			}
			if _, err = a.Attest(ctx, q); err == nil {
				t.Fatal("generic attestor accepted scan artifact")
			}
			genericAttestor := a
			genericAttestor.Policy.Purpose = ""
			if _, err = genericAttestor.Attest(ctx, q); err == nil {
				t.Fatal("generic attestor accepted scanner artifact with generic policy")
			}
			if host.calls != 1 || ci.called != 2 {
				t.Fatal("authoritative sources not fetched exactly once")
			}
		})
	}
}
