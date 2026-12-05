package agentrunner

import (
	"context"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/execution"
)

func TestExactApprovalSelectionDoesNotFallBack(t *testing.T) {
	db := openAuthorityConsumptionDB(t)
	r := &Runner{db: db}
	ctx := context.Background()
	grant := execution.Grant{Operation: "private-source-read", Resource: "policy:fixture", Revision: "signed-grant:fixture"}
	for _, id := range []string{"exact", "other"} {
		insertApprovedCapabilityGrant(t, db, id, "run", grant)
	}
	insertApprovedCapabilityGrant(t, db, "wrong-run", "another-run", grant)
	if _, err := db.Exec("UPDATE approvals SET expires_at = ?", time.Now().UTC().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", " ", "missing", "wrong-run"} {
		if ok, err := r.consumeExactApprovedAuthority(ctx, "run", id, grant); err != nil || ok {
			t.Fatalf("unexpected selection %q: %v %v", id, ok, err)
		}
	}
	for _, wrong := range []execution.Grant{
		{Operation: grant.Operation, Resource: "policy:other", Revision: grant.Revision},
		{Operation: grant.Operation, Resource: grant.Resource, Revision: "signed-grant:other"},
	} {
		if ok, err := r.consumeExactApprovedAuthority(ctx, "run", "exact", wrong); err != nil || ok {
			t.Fatalf("drift authorized: %v %v", ok, err)
		}
	}
	if ok, err := r.consumeApprovedAuthority(ctx, "run", grant); err != nil || ok {
		t.Fatalf("generic lookup must not authorize source grants: %v %v", ok, err)
	}
	if ok, err := r.consumeExactApprovedAuthority(ctx, "run", "exact", grant); err != nil || !ok {
		t.Fatalf("exact grant denied: %v %v", ok, err)
	}
	if ok, err := r.consumeExactApprovedAuthority(ctx, "run", "exact", grant); err != nil || ok {
		t.Fatalf("replay authorized: %v %v", ok, err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM approvals WHERE metadata LIKE '%authority_consumed_at%'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("sibling burned: %d %v", count, err)
	}
	if ok, err := r.consumeExactApprovedAuthority(ctx, "run", "other", grant); err != nil || !ok {
		t.Fatalf("unconsumed sibling denied: %v %v", ok, err)
	}
}

func TestExactApprovalSelectionRequiresFiniteExpiry(t *testing.T) {
	db := openAuthorityConsumptionDB(t)
	r := &Runner{db: db}
	grant := execution.Grant{Operation: "private-source-read", Resource: "policy:fixture", Revision: "signed-grant:fixture"}
	insertApprovedCapabilityGrant(t, db, "approval", "run", grant)
	if ok, err := r.consumeExactApprovedAuthority(context.Background(), "run", "approval", grant); err != nil || ok {
		t.Fatalf("unbounded approval admitted: %v %v", ok, err)
	}
	if _, err := db.Exec("UPDATE approvals SET expires_at = ?", time.Now().UTC().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.consumeExactApprovedAuthority(context.Background(), "run", "approval", grant); err != nil || ok {
		t.Fatalf("expired approval admitted: %v %v", ok, err)
	}
}
