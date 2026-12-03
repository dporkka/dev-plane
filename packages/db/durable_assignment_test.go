package db

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

func exerciseDurableAssignment(t *testing.T, a *DB, id, run, org, repo, digest string) {
	t.Helper()
	ctx := context.Background()
	fixture, key := signedAssignmentFixture(t)
	fixture.WorkerID = id
	fixture.Policy.PipelineID = id
	fixture.RunID = run
	fixture.OrganizationID = org
	fixture.RepositoryID = repo
	fixture.CommandSHA256 = digest
	issue := func(res, attempt string) TrustedDispatchAssignment {
		t.Helper()
		if e := a.ReserveBoundDispatch(ctx, id, res, 2, digest, 1, 1); e != nil {
			t.Fatal(e)
		}
		x := fixture
		x.ReservationID = res
		x.Policy.AttemptID = attempt
		r := x.Receipt.Record
		r.WorkerID = id
		r.PipelineID = x.Policy.PipelineID
		r.AttemptID = attempt
		var e error
		x.Receipt, e = rp.SignRemoteCIReceipt(r, x.Policy.SignerKeyID, key)
		if e != nil {
			t.Fatal(e)
		}
		return x
	}
	deny := func(label string, e error) {
		t.Helper()
		if e == nil {
			t.Fatalf("%s accepted", label)
		}
	}
	check := func(res, wantAssignment, wantDispatch string) {
		t.Helper()
		var assignment, dispatch string
		e := a.QueryRowContext(ctx, "SELECT a.state,d.status FROM scheduler_dispatch_assignments a JOIN worker_dispatch_reservations d ON d.worker_id=a.worker_id AND d.reservation_id=a.reservation_id WHERE a.worker_id=$1 AND a.reservation_id=$2", id, res).Scan(&assignment, &dispatch)
		if e != nil || assignment != wantAssignment || dispatch != wantDispatch {
			t.Fatalf("%s: %s %s %v", res, assignment, dispatch, e)
		}
	}
	x := issue("durable-revoked", "attempt-revoked")
	bad := x
	bad.Receipt.Signature = "bad"
	deny("unsigned issue", a.IssueDispatchAssignment(ctx, bad))
	bad = x
	bad.OrganizationID = repo
	deny("wrong tenant", a.IssueDispatchAssignment(ctx, bad))
	if e := a.IssueDispatchAssignment(ctx, x); e != nil {
		t.Fatal(e)
	}
	deny("duplicate issue", a.IssueDispatchAssignment(ctx, x))
	dup := issue("durable-duplicate", "attempt-revoked")
	deny("duplicate CI attempt", a.IssueDispatchAssignment(ctx, dup))
	deny("legacy redeem", a.RedeemBoundDispatch(ctx, id, x.ReservationID, 2, digest))
	deny("legacy atomic redeem", a.RedeemAndBindArtifactDispatchRun(ctx, id, x.ReservationID, 2, digest, run, org, repo, "lease"))
	deny("legacy cancel", a.FinishWorkerDispatch(ctx, id, x.ReservationID, 2, false))
	if e := a.RevokeDispatchAssignment(ctx, id, x.ReservationID, 2, digest); e != nil {
		t.Fatal(e)
	}
	check(x.ReservationID, "revoked", "cancelled")
	deny("revoked redemption", NewDurableAssignmentRedemption(a).RedeemBoundDispatch(ctx, id, x.ReservationID, 2, digest))
	deny("revoked reissue", a.IssueDispatchAssignment(ctx, x))
	y := issue("durable-valid", "attempt-valid")
	if e := a.IssueDispatchAssignment(ctx, y); e != nil {
		t.Fatal(e)
	}
	ca, k, roots := makeRedemptionCA(t)
	srv := httptest.NewUnstartedServer(NewWorkerRedemptionHandler(NewDurableAssignmentRedemption(a), roots))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots}
	srv.StartTLS()
	defer srv.Close()
	request := func(worker, hash string) int {
		tr := srv.Client().Transport.(*http.Transport).Clone()
		tr.TLSClientConfig.Certificates = []tls.Certificate{makeRedemptionClient(t, ca, k, "spiffe://dev-plane/workers/"+worker)}
		defer tr.CloseIdleConnections()
		body := `{"reservation_id":"durable-valid","generation":2,"command_sha256":"` + hash + `"}`
		resp, e := (&http.Client{Transport: tr}).Post(srv.URL+"/v1/worker-dispatch/redeem", "application/json", strings.NewReader(body))
		if e != nil {
			t.Error(e)
			return 0
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if request("other", digest) != 409 || request(id, strings.Repeat("b", 64)) != 409 {
		t.Fatal("foreign HTTP redemption accepted")
	}
	if _, e := a.ExecContext(ctx, "UPDATE agent_runs SET execution_lease_token='changed' WHERE id=$1", run); e != nil {
		t.Fatal(e)
	}
	if request(id, digest) != 409 {
		t.Fatal("changed lease accepted")
	}
	check(y.ReservationID, "issued", "reserved")
	if _, e := a.ExecContext(ctx, "UPDATE agent_runs SET execution_lease_token='lease' WHERE id=$1", run); e != nil {
		t.Fatal(e)
	}
	// Two concurrent decisions: redemption or revocation must win, never both.
	start := make(chan struct{})
	var wg sync.WaitGroup
	var status int
	var revoke error
	wg.Add(2)
	go func() { defer wg.Done(); <-start; status = request(id, digest) }()
	go func() {
		defer wg.Done()
		<-start
		revoke = a.RevokeDispatchAssignment(ctx, id, y.ReservationID, 2, digest)
	}()
	close(start)
	wg.Wait()
	if status == 204 && revoke != nil {
		check(y.ReservationID, "consumed", "dispatched")
		deny("unproven terminal", a.FinishWorkerDispatch(ctx, id, y.ReservationID, 2, true))
	} else if status == 409 && revoke == nil {
		check(y.ReservationID, "revoked", "cancelled")
	} else {
		t.Fatalf("invalid race HTTP=%d revoke=%v", status, revoke)
	}
	if request(id, digest) != 409 {
		t.Fatal("replay accepted")
	}
	completedAssignment := y
	if revoke == nil {
		z := issue("durable-after-revoke", "attempt-new")
		if e := a.IssueDispatchAssignment(ctx, z); e != nil {
			t.Fatal(e)
		}
		if e := NewDurableAssignmentRedemption(a).RedeemBoundDispatch(ctx, id, z.ReservationID, 2, digest); e != nil {
			t.Fatal(e)
		}
		check(z.ReservationID, "consumed", "dispatched")
		completedAssignment = z
	}
	exerciseTerminalReceipt(t, a, completedAssignment, key)
}
