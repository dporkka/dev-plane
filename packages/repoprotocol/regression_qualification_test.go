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

func TestRegressionQualificationRequiresIndependentExactScope(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	scope := RegressionQualificationScope{
		Repository: "example/repo", WorkItemID: "work", Generation: 2,
		BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40), TreeSHA: strings.Repeat("c", 40),
		ProposalSHA256: strings.Repeat("d", 64), ScenarioSHA256: strings.Repeat("e", 64),
		ImplementationAuthor: "implementation-agent", ScenarioAuthor: "holdout-author",
	}
	report := []byte("fixture report")
	digest := sha256.Sum256(report)
	statement := RegressionQualificationStatement{Version: 1, Scope: scope, ReportSHA256: hex.EncodeToString(digest[:])}
	raw, err := json.Marshal(statement)
	if err != nil {
		t.Fatal(err)
	}
	record := RemoteCIRecord{Version: 1, Provider: "fixture", Repository: scope.Repository, HeadSHA: scope.HeadSHA, PipelineID: "qualification", DefinitionSHA256: strings.Repeat("f", 64), RunID: "run", JobID: "job", AttemptID: "attempt", WorkerID: "worker", State: CIStateTerminal, Outcome: CIOutcomePassed, ExitCode: codePtr(0), QueuedAt: now.Add(-3 * time.Second), AssignedAt: now.Add(-2 * time.Second), StartedAt: now.Add(-time.Second), FinishedAt: now}
	sign := func(data []byte, purpose string) RemoteCIReceipt {
		t.Helper()
		rec := record
		hash := sha256.Sum256(data)
		rec.Artifacts = []CIArtifact{{Name: RegressionQualificationArtifact, SHA256: hex.EncodeToString(hash[:]), SizeBytes: int64(len(data))}}
		var receipt RemoteCIReceipt
		var e error
		if purpose == RegressionQualificationPurpose {
			receipt, e = SignRegressionQualificationReceipt(rec, "qualifier", priv)
		} else {
			receipt, e = SignRemoteCIReceipt(rec, "qualifier", priv)
		}
		if e != nil {
			t.Fatal(e)
		}
		return receipt
	}
	policy := RegressionQualificationPolicy{CI: RemoteCIPolicy{Purpose: RegressionQualificationPurpose, Provider: record.Provider, Repository: scope.Repository, DefinitionSHA256: record.DefinitionSHA256, SignerKeyID: "qualifier", PublicKey: pub, PipelineID: record.PipelineID, RunID: record.RunID, JobID: record.JobID, AttemptID: record.AttemptID}, Scope: scope, MaxAge: time.Minute}
	receipt := sign(raw, RegressionQualificationPurpose)
	if err := VerifyRegressionQualification(raw, report, receipt, policy, now); err != nil {
		t.Fatal(err)
	}
	// A signed qualification receipt is not a generic executable gate:
	// even pinned CI policy alone does not establish its report or scope.
	t.Run("generic_gate_cannot_consume_qualification_receipt", func(t *testing.T) {
		bundle := EvidenceBundle{WorkItemID: scope.WorkItemID, BaseSHA: scope.BaseSHA, HeadSHA: scope.HeadSHA, Gates: []GateEvidence{{Name: "test", Status: GatePassed, RemoteCI: &receipt}}}
		if bundle.ValidateHeadWithRemoteCI(scope.HeadSHA, map[string]RemoteCIPolicy{"test": policy.CI}) == nil {
			t.Fatal("generic gate accepted qualification receipt without statement or report")
		}
	})
	t.Run("reserved_gate_cannot_use_local_execution", func(t *testing.T) {
		bundle := EvidenceBundle{WorkItemID: scope.WorkItemID, BaseSHA: scope.BaseSHA, HeadSHA: scope.HeadSHA, Gates: []GateEvidence{{Name: "regression_qualification", Status: GatePassed, Command: "true", Execution: &GateExecution{SessionID: "session", AttemptID: "attempt", Outcome: GateExecutionCompleted, ExitCode: codePtr(0), StartedAt: now.Add(-time.Second), FinishedAt: now}}}}
		if bundle.ValidateHead(scope.HeadSHA) == nil {
			t.Fatal("reserved regression gate accepted local execution")
		}
	})
	t.Run("trusted_gate_and_landing_custody", func(t *testing.T) {
		input := RegressionGateInput{Statement: raw, Report: report, Policy: policy, Now: now}
		bundle := EvidenceBundle{WorkItemID: scope.WorkItemID, BaseSHA: scope.BaseSHA, HeadSHA: scope.HeadSHA, Gates: []GateEvidence{{Name: GateRegressionQualification, Status: GatePassed, RemoteCI: &receipt}, {Name: GateHumanApproval, Status: GatePassed}, {Name: GateIndependentReview, Status: GatePassed}}}
		if err := bundle.ValidateHeadWithRegression(scope.HeadSHA, nil, input); err != nil {
			t.Fatal(err)
		}
		if bundle.ValidateHeadWithRemoteCI(scope.HeadSHA, map[string]RemoteCIPolicy{GateRegressionQualification: policy.CI}) == nil {
			t.Fatal("legacy path accepted regression receipt")
		}
		bad := input
		bad.Report = []byte("changed")
		if bundle.ValidateHeadWithRegression(scope.HeadSHA, nil, bad) == nil {
			t.Fatal("tampered report accepted")
		}
		bad = input
		bad.Policy.Scope.WorkItemID = "different"
		if bundle.ValidateHeadWithRegression(scope.HeadSHA, nil, bad) == nil {
			t.Fatal("wrong work item accepted")
		}
		if bundle.ValidateHeadWithRegression(scope.HeadSHA, map[string]RemoteCIPolicy{GateRegressionQualification: policy.CI}, input) == nil {
			t.Fatal("ambiguous policy accepted")
		}
		missing := bundle
		missing.Gates = missing.Gates[1:]
		if missing.ValidateHeadWithRegression(scope.HeadSHA, nil, input) == nil {
			t.Fatal("missing required holdout accepted")
		}
		landingScope := FactoryLandingScope{OrganizationID: "tenant", PreparationID: "prep", WorkItemID: scope.WorkItemID, Repository: scope.Repository, PreviewSHA256: strings.Repeat("9", 64), BaseSHA: scope.BaseSHA, HeadSHA: scope.HeadSHA, Generation: scope.Generation}
		landingRaw, e := json.Marshal(FactoryLandingStatement{Version: 1, Scope: landingScope, Evidence: bundle})
		if e != nil {
			t.Fatal(e)
		}
		landingPub, landingPriv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		landingRecord := record
		landingRecord.PipelineID = "landing"
		landingRecord.RunID = "landing-run"
		hash := sha256.Sum256(landingRaw)
		landingRecord.Artifacts = []CIArtifact{{Name: factoryLandingArtifact, SHA256: hex.EncodeToString(hash[:]), SizeBytes: int64(len(landingRaw))}}
		landingReceipt, e := SignRemoteCIReceipt(landingRecord, "landing-key", landingPriv)
		if e != nil {
			t.Fatal(e)
		}
		landingPolicy := RemoteCIPolicy{Provider: record.Provider, Repository: scope.Repository, DefinitionSHA256: record.DefinitionSHA256, SignerKeyID: "landing-key", PublicKey: landingPub, PipelineID: landingRecord.PipelineID, RunID: landingRecord.RunID, JobID: record.JobID, AttemptID: record.AttemptID}
		gates := []string{GateRegressionQualification, GateIndependentReview, GateHumanApproval}
		if e := VerifyFactoryLandingWithRegression(landingRaw, landingReceipt, landingScope, gates, landingPolicy, nil, input); e != nil {
			t.Fatal(e)
		}
		if VerifyFactoryLanding(landingRaw, landingReceipt, landingScope, gates, landingPolicy, nil) == nil {
			t.Fatal("legacy landing bypassed custody")
		}
		bad = input
		bad.Policy.Scope.Generation++
		if VerifyFactoryLandingWithRegression(landingRaw, landingReceipt, landingScope, gates, landingPolicy, nil, bad) == nil {
			t.Fatal("wrong generation accepted")
		}
		bad = input
		bad.Policy.Scope.Repository = "other/repo"
		if VerifyFactoryLandingWithRegression(landingRaw, landingReceipt, landingScope, gates, landingPolicy, nil, bad) == nil {
			t.Fatal("wrong repository accepted")
		}
	})
	for _, mutate := range []func(*RegressionQualificationPolicy){
		func(p *RegressionQualificationPolicy) { p.Scope.Generation++ },
		func(p *RegressionQualificationPolicy) { p.Scope.TreeSHA = strings.Repeat("9", 40) },
		func(p *RegressionQualificationPolicy) { p.Scope.ScenarioSHA256 = strings.Repeat("9", 64) },
		func(p *RegressionQualificationPolicy) { p.Scope.ProposalSHA256 = strings.Repeat("9", 64) },
		func(p *RegressionQualificationPolicy) { p.CI.AttemptID = "new-attempt" },
		func(p *RegressionQualificationPolicy) { p.CI.Repository = "other/repo" },
	} {
		bad := policy
		mutate(&bad)
		if VerifyRegressionQualification(raw, report, receipt, bad, now) == nil {
			t.Fatal("wrong trusted scope accepted")
		}
	}
	if VerifyRegressionQualification(raw, report, receipt, policy, now.Add(2*time.Minute)) == nil {
		t.Fatal("stale receipt accepted")
	}
	if VerifyRegressionQualification(raw, []byte("changed"), receipt, policy, now) == nil {
		t.Fatal("changed report accepted")
	}
	if VerifyRegressionQualification(raw, report, sign(raw, ""), policy, now) == nil {
		t.Fatal("generic CI signer purpose accepted")
	}
	noncanonical := append(append([]byte(nil), raw...), ' ')
	if VerifyRegressionQualification(noncanonical, report, sign(noncanonical, RegressionQualificationPurpose), policy, now) == nil {
		t.Fatal("noncanonical statement accepted")
	}
	same := statement
	same.Scope.ScenarioAuthor = same.Scope.ImplementationAuthor
	bad := policy
	bad.Scope = same.Scope
	sameRaw, _ := json.Marshal(same)
	if VerifyRegressionQualification(sameRaw, report, sign(sameRaw, RegressionQualificationPurpose), bad, now) == nil {
		t.Fatal("self-authored holdout accepted")
	}
}
