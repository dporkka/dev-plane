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

func TestFactoryLandingRequiresSignedExactScopeAndAllGates(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	head := strings.Repeat("a", 40)
	base := strings.Repeat("b", 40)
	expected := FactoryLandingScope{OrganizationID: "tenant", PreparationID: "prep", WorkItemID: "work", Repository: "example/a", PreviewSHA256: strings.Repeat("c", 64), BaseSHA: base, HeadSHA: head, Generation: 2}
	bundle := EvidenceBundle{WorkItemID: expected.WorkItemID, BaseSHA: base, HeadSHA: head, Gates: []GateEvidence{
		{Name: "test", Status: GatePassed, Command: "go test ./...", Execution: &GateExecution{SessionID: "session", AttemptID: "attempt", Outcome: GateExecutionCompleted, StartedAt: now, FinishedAt: now.Add(time.Second), ExitCode: codePtr(0)}},
		{Name: GateIndependentReview, Status: GatePassed}, {Name: GateHumanApproval, Status: GatePassed},
	}}
	statement := FactoryLandingStatement{Version: 1, Scope: expected, Evidence: bundle}
	raw, e := json.Marshal(statement)
	if e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(raw)
	record := RemoteCIRecord{Version: 1, Provider: "fixture-landing", Repository: expected.Repository, HeadSHA: head, PipelineID: "landing", DefinitionSHA256: strings.Repeat("d", 64), RunID: "run", JobID: "job", AttemptID: "attempt", WorkerID: "worker", State: CIStateTerminal, Outcome: CIOutcomePassed, ExitCode: codePtr(0), QueuedAt: now, AssignedAt: now.Add(time.Second), StartedAt: now.Add(2 * time.Second), FinishedAt: now.Add(3 * time.Second), Artifacts: []CIArtifact{{Name: "factory-landing-v1.json", SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(raw))}}}
	receipt, e := SignRemoteCIReceipt(record, "landing-key", priv)
	if e != nil {
		t.Fatal(e)
	}
	policy := RemoteCIPolicy{Provider: record.Provider, Repository: record.Repository, DefinitionSHA256: record.DefinitionSHA256, SignerKeyID: "landing-key", PublicKey: pub, PipelineID: record.PipelineID, RunID: record.RunID, JobID: record.JobID, AttemptID: record.AttemptID}
	gates := []string{"test", GateIndependentReview, GateHumanApproval}
	if e = VerifyFactoryLanding(raw, receipt, expected, gates, policy, nil); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*FactoryLandingScope){
		func(s *FactoryLandingScope) { s.Generation++ },
		func(s *FactoryLandingScope) { s.OrganizationID = "other" },
		func(s *FactoryLandingScope) { s.PreparationID = "other" },
		func(s *FactoryLandingScope) { s.HeadSHA = strings.Repeat("f", 40) },
	} {
		bad := expected
		change(&bad)
		if e = VerifyFactoryLanding(raw, receipt, bad, gates, policy, nil); e == nil {
			t.Fatal("wrong scope accepted")
		}
	}
	if e = VerifyFactoryLanding(raw, receipt, expected, append(gates, "security"), policy, nil); e == nil {
		t.Fatal("missing gate accepted")
	}
	if e = VerifyFactoryLanding(append(append([]byte(nil), raw...), ' '), receipt, expected, gates, policy, nil); e == nil {
		t.Fatal("changed artifact accepted")
	}
	forged := receipt
	forged.Signature = ""
	if e = VerifyFactoryLanding(raw, forged, expected, gates, policy, nil); e == nil {
		t.Fatal("unsigned statement accepted")
	}
}
