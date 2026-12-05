package handlers

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"github.com/pressly/goose/v3"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/ai-dev-control-plane/api/internal/auth"
	"github.com/go-chi/chi/v5"
)

const (
	reviewOrg     = "a0000000-0000-4000-8000-000000000001"
	reviewCreator = "a0000000-0000-4000-8000-000000000002"
	reviewProject = "a0000000-0000-4000-8000-000000000003"
	reviewRepo    = "a0000000-0000-4000-8000-000000000004"
	reviewAdmin   = "a0000000-0000-4000-8000-000000000005"
	reviewMember  = "a0000000-0000-4000-8000-000000000006"
)

func reviewFixture(t *testing.T, db *sql.DB) (*Handler, string, string) {
	t.Helper()
	_, err := db.Exec(`
 UPDATE users SET role='owner' WHERE id=$1;
 `, reviewCreator)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []struct{ id, email, role string }{{reviewAdmin, "review-admin@example.test", "admin"}, {reviewMember, "review-member@example.test", "member"}} {
		if _, err = db.Exec("INSERT INTO users(id,organization_id,email,role) VALUES($1,$2,$3,$4)", entry.id, reviewOrg, entry.email, entry.role); err != nil {
			t.Fatal(err)
		}
	}
	h := &Handler{db: db}
	r := factoryDraftRequest(h, reviewCreator, reviewOrg, reviewProject, reviewRepo, factoryDraftFixture, true)
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	var draft factoryDraftReceipt
	if err = json.Unmarshal(r.Body.Bytes(), &draft); err != nil {
		t.Fatal(err)
	}
	return h, draft.ID, draft.SpecificationSHA256
}

func reviewCall(h *Handler, actor, org, repo, draft, pin, decision, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/review", strings.NewReader(body))
	req.Header.Set("X-Specification-SHA256", pin)
	if actor != "" {
		req = req.WithContext(auth.WithUser(req.Context(), &auth.Claims{UserID: actor, OrgID: org, Role: "owner"}))
	}
	route := chi.NewRouteContext()
	route.URLParams.Add("projectID", reviewProject)
	route.URLParams.Add("repositoryID", repo)
	route.URLParams.Add("draftID", draft)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, route))
	rec := httptest.NewRecorder()
	if decision == "approve" {
		h.ApproveFactoryDraft(rec, req)
	} else {
		h.RevokeFactoryDraft(rec, req)
	}
	return rec
}

func TestFactoryReviewApprovalAndRevocation(t *testing.T) {
	checkFactoryReviewApprovalAndRevocation(t, factoryDraftDB(t))
}

func checkFactoryReviewApprovalAndRevocation(t *testing.T, db *sql.DB) {
	t.Helper()
	h, draft, pin := reviewFixture(t, db)
	for _, tc := range []struct {
		actor, org, repo, pin, decision, body string
		want                                  int
	}{
		{"", reviewOrg, reviewRepo, pin, "approve", "", 401},
		{reviewMember, reviewOrg, reviewRepo, pin, "approve", "", 404},
		{reviewCreator, reviewOrg, reviewRepo, pin, "approve", "", 409},
		{reviewAdmin, "b0000000-0000-4000-8000-000000000001", reviewRepo, pin, "approve", "", 404},
		{reviewAdmin, reviewOrg, "b0000000-0000-4000-8000-000000000004", pin, "approve", "", 404},
		{reviewAdmin, reviewOrg, reviewRepo, strings.Repeat("0", 64), "approve", "", 409},
		{reviewAdmin, reviewOrg, reviewRepo, pin, "approve", `{"spending_authorized":true}`, 400},
		{reviewAdmin, reviewOrg, reviewRepo, pin, "revoke", "", 409},
	} {
		r := reviewCall(h, tc.actor, tc.org, tc.repo, draft, tc.pin, tc.decision, tc.body)
		if r.Code != tc.want {
			t.Fatalf("%s %d != %d: %s", tc.decision, r.Code, tc.want, r.Body.String())
		}
	}
	a := reviewCall(h, reviewAdmin, reviewOrg, reviewRepo, draft, pin, "approve", "")
	if a.Code != 201 {
		t.Fatal(a.Code, a.Body.String())
	}
	replay := reviewCall(h, reviewAdmin, reviewOrg, reviewRepo, draft, pin, "approve", "")
	if replay.Code != 200 || replay.Body.String() != a.Body.String() {
		t.Fatal(replay.Code, replay.Body.String())
	}
	var receipt map[string]any
	if err := json.Unmarshal(a.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt["execution_authorized"] != false || receipt["spending_authorized"] != false || receipt["production_authorized"] != false || receipt["max_spend_microusd"] != float64(0) {
		t.Fatal(receipt)
	}
	rev := reviewCall(h, reviewCreator, reviewOrg, reviewRepo, draft, pin, "revoke", "")
	if rev.Code != 201 {
		t.Fatal(rev.Code, rev.Body.String())
	}
	r2 := reviewCall(h, reviewCreator, reviewOrg, reviewRepo, draft, pin, "revoke", "")
	if r2.Code != 200 || r2.Body.String() != rev.Body.String() {
		t.Fatal(r2.Code, r2.Body.String())
	}
	if r := reviewCall(h, reviewAdmin, reviewOrg, reviewRepo, draft, pin, "approve", ""); r.Code != 409 {
		t.Fatal(r.Code, r.Body.String())
	}
	for table, want := range map[string]int{"factory_specification_reviews": 2, "tasks": 0, "agent_runs": 0} {
		var count int
		if e := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); e != nil || count != want {
			t.Fatal(table, count, e)
		}
	}
}

func TestFactoryReviewRejectsCorruptedDraftGraph(t *testing.T) {
	db := factoryDraftDB(t)
	h, draft, pin := reviewFixture(t, db)
	if _, e := db.Exec("DELETE FROM factory_specification_tasks WHERE draft_id=$1 AND task_id='T-002'", draft); e != nil {
		t.Fatal(e)
	}
	r := reviewCall(h, reviewAdmin, reviewOrg, reviewRepo, draft, pin, "approve", "")
	if r.Code != 409 {
		t.Fatal(r.Code, r.Body.String())
	}
	var n int
	if e := db.QueryRow("SELECT COUNT(*) FROM factory_specification_reviews").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}

func TestFactoryReviewRejectsChangedSourceBytes(t *testing.T) {
	db := factoryDraftDB(t)
	h, draft, pin := reviewFixture(t, db)
	sum := sha256.Sum256([]byte(factoryDraftFixture + " "))
	if _, e := db.Exec("UPDATE factory_specification_drafts SET payload=$1 WHERE id=$2", factoryDraftFixture+" ", draft); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{pin, hex.EncodeToString(sum[:])} {
		if r := reviewCall(h, reviewAdmin, reviewOrg, reviewRepo, draft, p, "approve", ""); r.Code != 409 {
			t.Fatal(r.Code, r.Body.String())
		}
	}
}

func TestFactoryReviewConcurrentReplaySQLite(t *testing.T) {
	checkFactoryReviewConcurrentReplay(t, factoryDraftDB(t))
}

func checkFactoryReviewConcurrentReplay(t *testing.T, db *sql.DB) {
	t.Helper()
	h, draft, pin := reviewFixture(t, db)
	for _, decision := range []string{"approve", "revoke"} {
		var wg sync.WaitGroup
		out := make(chan *httptest.ResponseRecorder, 8)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for attempt := 0; attempt < 8; attempt++ {
					r := reviewCall(h, reviewAdmin, reviewOrg, reviewRepo, draft, pin, decision, "")
					if r.Code != 500 || attempt == 7 {
						out <- r
						return
					}
				}
			}()
		}
		wg.Wait()
		close(out)
		created := 0
		var receipt string
		for r := range out {
			if r.Code == 201 {
				created++
			} else if r.Code != 200 {
				t.Fatalf("%s race: %d %s", decision, r.Code, r.Body.String())
			}
			if receipt == "" {
				receipt = r.Body.String()
			} else if receipt != r.Body.String() {
				t.Fatal("different receipt on replay")
			}
		}
		if created != 1 {
			t.Fatalf("%s created %d rows", decision, created)
		}
	}
	if _, e := db.Exec("UPDATE users SET deleted_at=CURRENT_TIMESTAMP WHERE id=$1", reviewAdmin); e != nil {
		t.Fatal(e)
	}
	if r := reviewCall(h, reviewAdmin, reviewOrg, reviewRepo, draft, pin, "revoke", ""); r.Code != 404 {
		t.Fatal(r.Code, r.Body.String())
	}
	for table, want := range map[string]int{"factory_specification_reviews": 2, "tasks": 0, "agent_runs": 0} {
		var n int
		if e := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != want {
			t.Fatal(table, n, e)
		}
	}
	// The DB itself refuses a positive spending grant in a review receipt.
	if _, e := db.Exec("UPDATE factory_specification_reviews SET max_spend_microusd=1 WHERE draft_id=$1", draft); e == nil {
		t.Fatal("positive spending grant unexpectedly accepted")
	}
}

func TestFactoryReviewConcurrentReplayPostgres(t *testing.T) {
	raw := os.Getenv("FACTORY_REVIEW_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires explicitly provisioned local disposable PostgreSQL")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() != "127.0.0.1" || u.Path != "/factory_review_test" {
		t.Fatal("refusing non-disposable PostgreSQL URL")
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
	checkFactoryReviewConcurrentReplay(t, db)
}
