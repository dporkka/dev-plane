package handlers

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

// Exercise the existing transaction-scoped resolver, not a second landing
// authority. All keys and identities here are disposable test fixtures.
func TestFactoryLandingResolverConsumesTrustedRegressionCustody(t *testing.T) {
	checkFactoryRegressionLanding(t, factoryDraftDB(t))
}

func checkFactoryRegressionLanding(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	req := factoryAdmissionRequest{OrganizationID: "fixture-tenant", PreviewSHA256: strings.Repeat("a", 64)}
	scope := rp.FactoryLandingScope{OrganizationID: req.OrganizationID, PreparationID: "fixture-prep", WorkItemID: "fixture-work", Repository: "example/repo", PreviewSHA256: req.PreviewSHA256, BaseSHA: strings.Repeat("b", 40), HeadSHA: strings.Repeat("c", 40), Generation: 2}
	rs := rp.RegressionQualificationScope{Repository: scope.Repository, WorkItemID: scope.WorkItemID, Generation: scope.Generation, BaseSHA: scope.BaseSHA, HeadSHA: scope.HeadSHA, TreeSHA: strings.Repeat("d", 40), ProposalSHA256: strings.Repeat("e", 64), ScenarioSHA256: strings.Repeat("f", 64), ImplementationAuthor: "fixture-implementer", ScenarioAuthor: "fixture-holdout"}
	report := []byte("fixture holdout report")
	statement, err := json.Marshal(rp.RegressionQualificationStatement{Version: 1, Scope: rs, ReportSHA256: factoryAdmissionDigest(report)})
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	sign := func(name string, raw []byte, regression bool) (rp.RemoteCIReceipt, rp.RemoteCIPolicy) {
		t.Helper()
		pub, priv, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		record := rp.RemoteCIRecord{Version: 1, Provider: "fixture", Repository: scope.Repository, HeadSHA: scope.HeadSHA, PipelineID: name, DefinitionSHA256: strings.Repeat("9", 64), RunID: "run-" + name, JobID: "job", AttemptID: "attempt", WorkerID: "worker", State: rp.CIStateTerminal, Outcome: rp.CIOutcomePassed, ExitCode: &zero, QueuedAt: now.Add(-3 * time.Second), AssignedAt: now.Add(-2 * time.Second), StartedAt: now.Add(-time.Second), FinishedAt: now, Artifacts: []rp.CIArtifact{{Name: name, SHA256: factoryAdmissionDigest(raw), SizeBytes: int64(len(raw))}}}
		var receipt rp.RemoteCIReceipt
		if regression {
			receipt, e = rp.SignRegressionQualificationReceipt(record, name, priv)
		} else {
			receipt, e = rp.SignRemoteCIReceipt(record, name, priv)
		}
		if e != nil {
			t.Fatal(e)
		}
		return receipt, rp.RemoteCIPolicy{Purpose: receipt.Purpose, Provider: record.Provider, Repository: record.Repository, DefinitionSHA256: record.DefinitionSHA256, SignerKeyID: name, PublicKey: pub, PipelineID: record.PipelineID, RunID: record.RunID, JobID: record.JobID, AttemptID: record.AttemptID}
	}
	rr, rc := sign(rp.RegressionQualificationArtifact, statement, true)
	input := rp.RegressionGateInput{Statement: statement, Report: report, Policy: rp.RegressionQualificationPolicy{Scope: rs, CI: rc, MaxAge: time.Minute}, Now: now}
	gates := []string{rp.GateRegressionQualification, rp.GateIndependentReview, rp.GateHumanApproval}
	row := factoryClaimRow{item: rp.WorkItem{ID: scope.WorkItemID, Repository: scope.Repository, BaseSHA: scope.BaseSHA, RequiredGates: gates}, generation: scope.Generation}
	bundle := rp.EvidenceBundle{WorkItemID: scope.WorkItemID, BaseSHA: scope.BaseSHA, HeadSHA: scope.HeadSHA, Gates: []rp.GateEvidence{{Name: rp.GateRegressionQualification, Status: rp.GatePassed, RemoteCI: &rr}, {Name: rp.GateIndependentReview, Status: rp.GatePassed}, {Name: rp.GateHumanApproval, Status: rp.GatePassed}}}
	raw, err := json.Marshal(rp.FactoryLandingStatement{Version: 1, Scope: scope, Evidence: bundle})
	if err != nil {
		t.Fatal(err)
	}
	receipt, landing := sign("factory-landing-v1.json", raw, false)
	h := &Handler{db: db}
	policy := factoryLandingPolicy{HeadSHA: scope.HeadSHA, Landing: landing, Regression: &input}
	h.factoryLandingTrust = func(_ context.Context, gotTx *sql.Tx, got rp.FactoryLandingScope) (factoryLandingPolicy, error) {
		want := scope
		want.HeadSHA = ""
		if gotTx != tx || got != want {
			return factoryLandingPolicy{}, errFactoryAdmission
		}
		return policy, nil
	}
	if head, e := h.verifyFactoryLanding(ctx, tx, req, scope.PreparationID, row, raw, receipt); e != nil || head != scope.HeadSHA {
		t.Fatalf("trusted qualification rejected: %s %v", head, e)
	}
	policy.Regression = nil
	if _, e := h.verifyFactoryLanding(ctx, tx, req, scope.PreparationID, row, raw, receipt); e == nil {
		t.Fatal("missing regression custody admitted")
	}
	bad := input
	bad.Report = []byte("tampered")
	policy.Regression = &bad
	if _, e := h.verifyFactoryLanding(ctx, tx, req, scope.PreparationID, row, raw, receipt); e == nil {
		t.Fatal("tampered custody admitted")
	}
	bad = input
	bad.Policy.Scope.Generation++
	policy.Regression = &bad
	if _, e := h.verifyFactoryLanding(ctx, tx, req, scope.PreparationID, row, raw, receipt); e == nil {
		t.Fatal("stale generation admitted")
	}
	bad = input
	bad.Policy.MaxAge = time.Nanosecond
	bad.Now = now
	policy.Regression = &bad
	if _, e := h.verifyFactoryLanding(ctx, tx, req, scope.PreparationID, row, raw, receipt); e == nil {
		t.Fatal("expired qualification admitted using caller clock")
	}
	h.factoryLandingTrust = func(context.Context, *sql.Tx, rp.FactoryLandingScope) (factoryLandingPolicy, error) {
		return factoryLandingPolicy{}, errFactoryAdmission
	}
	if _, e := h.verifyFactoryLanding(ctx, tx, req, scope.PreparationID, row, raw, receipt); e == nil {
		t.Fatal("revoked resolver accepted")
	}
}
