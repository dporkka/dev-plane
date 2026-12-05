package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/execution"
)

func TestFactoryActivationFollowsPersistedClaimGeneration(t *testing.T) {
	db := factoryDraftDB(t)
	h, req, prep := preparedClaimFixture(t, db)
	ctx := context.Background()
	ids, e := h.promoteFactoryWork(ctx, req, prep)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	claim, e := h.claimFactoryWork(ctx, req, prep, ids[0], "worker-one", now, time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	a, e := h.factoryPlanningActivation(ctx, req, prep, claim, now)
	if e != nil || a.Epoch != 1 {
		t.Fatal(a, e)
	}
	g := execution.Grant{Operation: "fixture", Resource: ids[0], Revision: req.PreviewSHA256}
	first, e := execution.NewEffectIntent(a, 1, g, []byte("fixture"))
	if e != nil {
		t.Fatal(e)
	}
	next, e := h.claimFactoryWork(ctx, req, prep, ids[0], "worker-two", now.Add(time.Minute), time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	b, e := h.factoryPlanningActivation(ctx, req, prep, next, now.Add(time.Minute))
	if e != nil || b.Epoch != 2 || b.ID != a.ID || b.RunID != a.RunID {
		t.Fatal(b, e)
	}
	second, e := execution.NewEffectIntent(b, 1, g, []byte("fixture"))
	if e != nil || second.ID != first.ID {
		t.Fatal(second, e)
	}
	if e = first.AuthorizeAgainst(b); e == nil {
		t.Fatal("old intent survived takeover")
	}
	if _, e = h.factoryPlanningActivation(ctx, req, prep, claim, now.Add(time.Minute)); e == nil {
		t.Fatal("old claim reactivated")
	}
	forged := next
	forged.ExecutionAuthorized = true
	if _, e = h.factoryPlanningActivation(ctx, req, prep, forged, now.Add(time.Minute)); e == nil {
		t.Fatal("execution authorization escalated")
	}
	r := reviewCall(h, reviewCreator, reviewOrg, reviewRepo, req.DraftID, req.Preview.SpecificationSHA256, "revoke", "")
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	if _, e = h.factoryPlanningActivation(ctx, req, prep, next, now.Add(time.Minute)); e == nil {
		t.Fatal("revoked claim reactivated")
	}
}
