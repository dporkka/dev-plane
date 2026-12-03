package db

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

// Uses the real worker-authenticated HTTP handler, signed assignment
// verifier and database atomic operation. Assignment issuer is a fixture.
func exerciseAssignmentRedemptionHTTP(t *testing.T, db *DB, id, run, org, repo, digest string, reserved func()) {
	t.Helper()
	assignment, key := signedAssignmentFixture(t)
	assignment.WorkerID = id
	assignment.ReservationID = "atomic"
	assignment.RunID = run
	assignment.OrganizationID = org
	assignment.RepositoryID = repo
	assignment.CommandSHA256 = digest
	record := assignment.Receipt.Record
	record.WorkerID = id
	signed, e := rp.SignRemoteCIReceipt(record, "fixture", key)
	if e != nil {
		t.Fatal(e)
	}
	assignment.Receipt = signed
	ca, private, roots := makeRedemptionCA(t)
	// Resolve a fresh immutable copy on every call; test source is not
	// derived from the untrusted request payload.
	wrong := assignment
	wrong.LeaseToken = "wrong"
	testRequest := func(a TrustedDispatchAssignment, worker, body string) int {
		t.Helper()
		srv := httptest.NewUnstartedServer(NewWorkerRedemptionHandler(NewAssignmentRedemption(db, assignmentFixtureResolver{a: a}), roots))
		srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots}
		srv.StartTLS()
		defer srv.Close()
		tr := srv.Client().Transport.(*http.Transport).Clone()
		tr.TLSClientConfig.Certificates = []tls.Certificate{makeRedemptionClient(t, ca, private, "spiffe://dev-plane/workers/"+worker)}
		defer tr.CloseIdleConnections()
		r, e := (&http.Client{Transport: tr}).Post(srv.URL+"/v1/worker-dispatch/redeem", "application/json", strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		return r.StatusCode
	}
	body := `{"reservation_id":"atomic","generation":2,"command_sha256":"` + digest + `"}`
	if status := testRequest(assignment, "wrong-worker", body); status != 409 {
		t.Fatalf("wrong worker HTTP %d", status)
	}
	reserved()
	if status := testRequest(assignment, id, strings.Replace(body, "}", `,"run_id":"forged"}`, 1)); status != 400 {
		t.Fatalf("worker supplied run HTTP %d", status)
	}
	reserved()
	if status := testRequest(wrong, id, body); status != 409 {
		t.Fatalf("wrong lease HTTP %d", status)
	}
	reserved()
	if status := testRequest(assignment, id, body); status != 204 {
		t.Fatalf("valid HTTP %d", status)
	}
	if status := testRequest(assignment, id, body); status != 409 {
		t.Fatalf("replay HTTP %d", status)
	}
}
