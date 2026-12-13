package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/api/internal/auth"
	"github.com/ai-dev-control-plane/api/internal/budget"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

// The caller supplies a disposable, migrated PostgreSQL database only.
// Unique test identities keep this fixture isolated from other acceptance tests.
func TestModelUsagePostgres(t *testing.T) {
	dsn := os.Getenv("DEV_PLANE_USAGE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable migrated PostgreSQL")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	type ids struct{ org, user, project, repo, task, run string }
	seed := func() ids {
		t.Helper()
		i := ids{uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()}
		for _, q := range []struct {
			s    string
			args []any
		}{
			{"INSERT INTO organizations(id,name,slug) VALUES($1,'Usage test',$1::uuid::text)", []any{i.org}},
			{"INSERT INTO users(id,organization_id,email,role) VALUES($1,$2,'usage@example.invalid','owner')", []any{i.user, i.org}},
			{"INSERT INTO projects(id,organization_id,name,slug) VALUES($1,$2,'Usage test',$1::uuid::text)", []any{i.project, i.org}},
			{"INSERT INTO repositories(id,project_id,owner,name,full_name,clone_url) VALUES($1,$2,'test','usage','test/usage','https://example.invalid/test/usage')", []any{i.repo, i.project}},
			{"INSERT INTO tasks(id,project_id,repository_id,created_by,title) VALUES($1,$2,$3,$4,'Usage test')", []any{i.task, i.project, i.repo, i.user}},
			{"INSERT INTO agent_runs(id,task_id) VALUES($1,$2)", []any{i.run, i.task}},
		} {
			if _, err := db.ExecContext(ctx, q.s, q.args...); err != nil {
				t.Fatal(err)
			}
		}
		return i
	}
	a, b := seed(), seed()
	start := time.Now().UTC().Add(-time.Minute)
	e := budget.NewEngine(db)
	for _, v := range []struct {
		i               ids
		provider, model string
		in, out         int
		cost            float64
	}{
		{a, "openai", "luna", 100, 20, .125},
		{a, "openai", "luna", 50, 10, .125},
		{a, "other", "luna", 200, 30, .5},
		{b, "openai", "luna", 9000, 9000, 99},
	} {
		if err := e.RecordUsage(ctx, v.i.run, v.i.task, v.model, v.provider, v.in, v.out, v.cost, 1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO model_usage(id,agent_run_id,task_id,model,provider,prompt_tokens,completion_tokens,total_tokens,cost) VALUES ($1,$2,$3,'luna','openai',10,5,0,.25),($4,$5,$3,'luna','openai',999,999,1998,99)`, uuid.NewString(), a.run, a.task, uuid.NewString(), b.run); err != nil {
		t.Fatal(err)
	}
	until := time.Now().UTC().Add(time.Minute)
	h := NewHandler(db, slog.Default())
	r := chi.NewRouter()
	r.Get("/organizations/{orgID}/model-usage", h.GetModelUsage)
	request := func(org, role string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/organizations/"+org+"/model-usage?from="+start.Format(time.RFC3339Nano)+"&until="+until.Format(time.RFC3339Nano), nil)
		req = req.WithContext(auth.WithUser(req.Context(), &auth.Claims{UserID: a.user, OrgID: a.org, Role: role}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	response := request(a.org, "owner")
	if response.Code != 200 {
		t.Fatalf("owner report: %d %s", response.Code, response.Body.String())
	}
	var report ModelUsageReport
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Rows) != 2 || report.Source != "recorded_legacy" || report.Rows[0].TotalTokens != 195 || report.Rows[0].Calls != 3 || report.Rows[0].RecordedCostUSD != .5 || report.Rows[1].TotalTokens != 230 {
		t.Fatalf("unexpected report %+v", report)
	}
	if got := request(b.org, "owner").Code; got != 404 {
		t.Fatalf("foreign organization = %d", got)
	}
	if got := request(a.org, "member").Code; got != 403 {
		t.Fatalf("member = %d", got)
	}
}
