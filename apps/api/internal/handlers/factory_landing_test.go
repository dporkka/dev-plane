package handlers

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"github.com/pressly/goose/v3"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

func TestFactoryLandingUnblocksDependencyOnlyWithLiveTrust(t *testing.T) {
	checkFactoryLanding(t, factoryDraftDB(t))
}

func checkFactoryLanding(t *testing.T, db *sql.DB) {
	t.Helper()
	h, req, prep := preparedClaimFixture(t, db)
	ctx := context.Background()
	ids, e := h.promoteFactoryWork(ctx, req, prep)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c, e := h.claimFactoryWork(ctx, req, prep, ids[0], "worker", now, time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	scope := rp.FactoryLandingScope{OrganizationID: req.OrganizationID, PreparationID: prep, WorkItemID: ids[0], Repository: req.Preview.Repository, PreviewSHA256: req.PreviewSHA256, BaseSHA: req.Preview.BaseSHA, HeadSHA: strings.Repeat("e", 40), Generation: c.Generation}
	zero := 0
	bundle := rp.EvidenceBundle{WorkItemID: ids[0], BaseSHA: scope.BaseSHA, HeadSHA: scope.HeadSHA, Gates: []rp.GateEvidence{
		{Name: "test", Status: rp.GatePassed, Command: "go test ./...", Execution: &rp.GateExecution{SessionID: "session", AttemptID: "attempt", Outcome: rp.GateExecutionCompleted, StartedAt: now, FinishedAt: now.Add(time.Second), ExitCode: &zero}},
		{Name: rp.GateIndependentReview, Status: rp.GatePassed}, {Name: rp.GateHumanApproval, Status: rp.GatePassed},
	}}
	raw, e := json.Marshal(rp.FactoryLandingStatement{Version: 1, Scope: scope, Evidence: bundle})
	if e != nil {
		t.Fatal(e)
	}
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	record := rp.RemoteCIRecord{Version: 1, Provider: "fixture-landing", Repository: scope.Repository, HeadSHA: scope.HeadSHA, PipelineID: "landing", DefinitionSHA256: strings.Repeat("f", 64), RunID: "run", JobID: "job", AttemptID: "attempt", WorkerID: "worker", State: rp.CIStateTerminal, Outcome: rp.CIOutcomePassed, ExitCode: &zero, QueuedAt: now, AssignedAt: now.Add(time.Second), StartedAt: now.Add(2 * time.Second), FinishedAt: now.Add(3 * time.Second), Artifacts: []rp.CIArtifact{{Name: "factory-landing-v1.json", SHA256: factoryAdmissionDigest(raw), SizeBytes: int64(len(raw))}}}
	receipt, e := rp.SignRemoteCIReceipt(record, "landing-key", priv)
	if e != nil {
		t.Fatal(e)
	}
	if e = h.completeFactoryPlanningWork(ctx, req, prep, c, now.Add(4*time.Second), raw, receipt); e == nil {
		t.Fatal("missing landing trust accepted")
	}
	policy := rp.RemoteCIPolicy{Provider: record.Provider, Repository: record.Repository, DefinitionSHA256: record.DefinitionSHA256, SignerKeyID: "landing-key", PublicKey: pub, PipelineID: record.PipelineID, RunID: record.RunID, JobID: record.JobID, AttemptID: record.AttemptID}
	h.factoryLandingTrust = func(_ context.Context, _ *sql.Tx, got rp.FactoryLandingScope) (factoryLandingPolicy, error) {
		want := scope
		want.HeadSHA = ""
		if got != want {
			return factoryLandingPolicy{}, errFactoryAdmission
		}
		return factoryLandingPolicy{HeadSHA: scope.HeadSHA, Landing: policy}, nil
	}
	forged := receipt
	forged.Signature = ""
	if e = h.completeFactoryPlanningWork(ctx, req, prep, c, now.Add(4*time.Second), raw, forged); e == nil {
		t.Fatal("unsigned landing accepted")
	}
	if e = h.completeFactoryPlanningWork(ctx, req, prep, c, now.Add(4*time.Second), raw, receipt); e != nil {
		t.Fatal(e)
	}
	if e = h.checkFactoryClaim(ctx, req, prep, c, now.Add(4*time.Second)); e == nil {
		t.Fatal("completed lease still live")
	}
	trust := h.factoryLandingTrust
	h.factoryLandingTrust = nil
	if _, e = h.claimFactoryWork(ctx, req, prep, ids[1], "next", now.Add(5*time.Second), time.Minute); e == nil {
		t.Fatal("dependency admitted without live landing trust")
	}
	h.factoryLandingTrust = trust
	if _, e = h.claimFactoryWork(ctx, req, prep, ids[1], "next", now.Add(5*time.Second), time.Minute); e != nil {
		t.Fatal("verified dependency not unblocked", e)
	}
	if _, e = db.Exec("UPDATE factory_work_landings SET statement_payload='{}' WHERE work_item_id=$1", ids[0]); e != nil {
		t.Fatal(e)
	}
	if _, e = h.claimFactoryWork(ctx, req, prep, ids[1], "next", now.Add(2*time.Minute), time.Minute); e == nil {
		t.Fatal("corrupt landing accepted")
	}
}

func TestFactoryLandingPostgres(t *testing.T) {
	raw := os.Getenv("FACTORY_LANDING_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires local disposable PostgreSQL")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() != "127.0.0.1" || u.Path != "/factory_landing_test" {
		t.Fatal("refusing non-disposable database")
	}
	db, e := sql.Open("postgres", raw)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	if e = goose.SetDialect("postgres"); e != nil {
		t.Fatal(e)
	}
	if e = goose.Up(db, "../../../../packages/db/migrations"); e != nil {
		t.Fatal(e)
	}
	seedFactoryDraftDB(t, db)
	checkFactoryLanding(t, db)
	checkFactoryRegressionLanding(t, db)
}
