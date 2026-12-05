package handlers

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	_ "github.com/lib/pq"
	"github.com/pressly/goose/v3"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ai-dev-control-plane/api/internal/auth"
	"github.com/go-chi/chi/v5"
	_ "github.com/mattn/go-sqlite3"
)

const factoryDraftFixture = `{"version":"factory.spec.v1","source_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","application":{"version":1,"name":"sample","backend":"go","ui":"none","database":"postgres","deployment":"local"},"requirements":[{"id":"REQ-001","description":"Health endpoint"}],"tasks":[{"id":"T-001","title":"Foundation","depends_on":[],"acceptance":["Harness runs"]},{"id":"T-002","title":"Health","requirement_id":"REQ-001","depends_on":["T-001"],"acceptance":["Health returns success"]}],"spending_authorized":false,"production_authorized":false,"execution_authorized":false,"review_required":true}`

func factoryDraftDB(t *testing.T) *sql.DB {
	t.Helper()
	db, e := sql.Open("sqlite3", filepath.Join(t.TempDir(), "drafts.db")+"?_foreign_keys=on&_busy_timeout=5000")
	if e != nil {
		t.Fatal(e)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if _, e = db.Exec("PRAGMA foreign_keys=OFF"); e != nil {
		t.Fatal(e)
	}
	schema, e := os.ReadFile("../../../../packages/db/schema.sql")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(string(schema)); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("PRAGMA foreign_keys=ON"); e != nil {
		t.Fatal(e)
	}
	seedFactoryDraftDB(t, db)
	return db
}

func factoryDraftRequest(h *Handler, user, org, project, repo, raw string, goodPin bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/draft", strings.NewReader(raw))
	sum := sha256.Sum256([]byte(raw))
	pin := hex.EncodeToString(sum[:])
	if !goodPin {
		pin = strings.Repeat("0", 64)
	}
	req.Header.Set("X-Specification-SHA256", pin)
	if user != "" {
		req = req.WithContext(auth.WithUser(req.Context(), &auth.Claims{UserID: user, OrgID: org}))
	}
	rc := chi.NewRouteContext()
	rc.URLParams.Add("projectID", project)
	rc.URLParams.Add("repositoryID", repo)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
	rec := httptest.NewRecorder()
	h.CreateFactoryDraft(rec, req)
	return rec
}

func TestFactoryDraftAdmissionIsTenantBoundAndIdempotent(t *testing.T) {
	db := factoryDraftDB(t)
	h := &Handler{db: db}
	for _, tc := range []struct {
		user, org, project, repo string
		want                     int
	}{
		{"", "", "a0000000-0000-4000-8000-000000000003", "a0000000-0000-4000-8000-000000000004", 401},
		{"b0000000-0000-4000-8000-000000000002", "a0000000-0000-4000-8000-000000000001", "a0000000-0000-4000-8000-000000000003", "a0000000-0000-4000-8000-000000000004", 404},
		{"a0000000-0000-4000-8000-000000000002", "a0000000-0000-4000-8000-000000000001", "a0000000-0000-4000-8000-000000000003", "b0000000-0000-4000-8000-000000000004", 404},
		{"a0000000-0000-4000-8000-000000000002", "a0000000-0000-4000-8000-000000000001", "b0000000-0000-4000-8000-000000000003", "b0000000-0000-4000-8000-000000000004", 404},
	} {
		if r := factoryDraftRequest(h, tc.user, tc.org, tc.project, tc.repo, factoryDraftFixture, true); r.Code != tc.want {
			t.Fatalf("scope result %d != %d: %s", r.Code, tc.want, r.Body.String())
		}
	}
	first := factoryDraftRequest(h, "a0000000-0000-4000-8000-000000000002", "a0000000-0000-4000-8000-000000000001", "a0000000-0000-4000-8000-000000000003", "a0000000-0000-4000-8000-000000000004", factoryDraftFixture, true)
	if first.Code != 201 {
		t.Fatalf("create %d %s", first.Code, first.Body.String())
	}
	replay := factoryDraftRequest(h, "a0000000-0000-4000-8000-000000000002", "a0000000-0000-4000-8000-000000000001", "a0000000-0000-4000-8000-000000000003", "a0000000-0000-4000-8000-000000000004", factoryDraftFixture, true)
	if replay.Code != 200 || replay.Body.String() != first.Body.String() {
		t.Fatalf("replay %d %s vs %s", replay.Code, replay.Body.String(), first.Body.String())
	}
	var receipt struct {
		ID                  string `json:"id"`
		TaskCount           int    `json:"task_count"`
		ExecutionAuthorized bool   `json:"execution_authorized"`
	}
	if e := json.Unmarshal(first.Body.Bytes(), &receipt); e != nil || receipt.ID == "" || receipt.TaskCount != 2 || receipt.ExecutionAuthorized {
		t.Fatalf("receipt %+v %v", receipt, e)
	}
	for table, want := range map[string]int{"factory_specification_drafts": 1, "factory_specification_tasks": 2, "tasks": 0} {
		var n int
		if e := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != want {
			t.Fatalf("%s: %d %v", table, n, e)
		}
	}
	if _, e := db.Exec("UPDATE users SET deleted_at=CURRENT_TIMESTAMP WHERE id='a0000000-0000-4000-8000-000000000002'"); e != nil {
		t.Fatal(e)
	}
	if r := factoryDraftRequest(h, "a0000000-0000-4000-8000-000000000002", "a0000000-0000-4000-8000-000000000001", "a0000000-0000-4000-8000-000000000003", "a0000000-0000-4000-8000-000000000004", factoryDraftFixture, true); r.Code != 404 {
		t.Fatalf("revoked replay: %d", r.Code)
	}
}

func TestFactoryDraftAdmissionRejectsInvalidAndRollsBack(t *testing.T) {
	db := factoryDraftDB(t)
	h := &Handler{db: db}
	for _, tc := range []struct {
		raw string
		pin bool
	}{
		{factoryDraftFixture, false},
		{strings.Replace(factoryDraftFixture, `"execution_authorized":false`, `"execution_authorized":true`, 1), true},
		{strings.Replace(factoryDraftFixture, `"depends_on":[]`, `"depends_on":["T-002"]`, 1), true},
	} {
		if r := factoryDraftRequest(h, "a0000000-0000-4000-8000-000000000002", "a0000000-0000-4000-8000-000000000001", "a0000000-0000-4000-8000-000000000003", "a0000000-0000-4000-8000-000000000004", tc.raw, tc.pin); r.Code != 400 {
			t.Fatalf("invalid draft %d %s", r.Code, r.Body.String())
		}
	}
	if _, e := db.Exec(`CREATE TRIGGER deny_second_draft_task BEFORE INSERT ON factory_specification_tasks WHEN NEW.task_id='T-002' BEGIN SELECT RAISE(ABORT,'test failure'); END`); e != nil {
		t.Fatal(e)
	}
	if r := factoryDraftRequest(h, "a0000000-0000-4000-8000-000000000002", "a0000000-0000-4000-8000-000000000001", "a0000000-0000-4000-8000-000000000003", "a0000000-0000-4000-8000-000000000004", factoryDraftFixture, true); r.Code != 500 {
		t.Fatalf("rollback %d %s", r.Code, r.Body.String())
	}
	for _, table := range []string{"factory_specification_drafts", "factory_specification_tasks", "tasks"} {
		var n int
		if e := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != 0 {
			t.Fatalf("partial write %s: %d %v", table, n, e)
		}
	}
}

func seedFactoryDraftDB(t *testing.T, db *sql.DB) {
	t.Helper()
	_, e := db.Exec(`
 INSERT INTO organizations(id,name,slug) VALUES ('a0000000-0000-4000-8000-000000000001','A','a'),('b0000000-0000-4000-8000-000000000001','B','b');
 INSERT INTO users(id,organization_id,email) VALUES ('a0000000-0000-4000-8000-000000000002','a0000000-0000-4000-8000-000000000001','a@example.test'),('b0000000-0000-4000-8000-000000000002','b0000000-0000-4000-8000-000000000001','b@example.test');
 INSERT INTO projects(id,organization_id,name,slug) VALUES ('a0000000-0000-4000-8000-000000000003','a0000000-0000-4000-8000-000000000001','A','a'),('b0000000-0000-4000-8000-000000000003','b0000000-0000-4000-8000-000000000001','B','b');
 INSERT INTO repositories(id,project_id,owner,name,full_name,clone_url) VALUES ('a0000000-0000-4000-8000-000000000004','a0000000-0000-4000-8000-000000000003','example','a','example/a','https://example.test/a'),('b0000000-0000-4000-8000-000000000004','b0000000-0000-4000-8000-000000000003','example','b','example/b','https://example.test/b');
 `)
	if e != nil {
		t.Fatal(e)
	}
}

func checkDraftConcurrentReplay(t *testing.T, db *sql.DB) {
	t.Helper()
	h := &Handler{db: db}
	const user = "a0000000-0000-4000-8000-000000000002"
	const org = "a0000000-0000-4000-8000-000000000001"
	const project = "a0000000-0000-4000-8000-000000000003"
	const repo = "a0000000-0000-4000-8000-000000000004"
	var wg sync.WaitGroup
	out := make(chan *httptest.ResponseRecorder, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for attempt := 0; attempt < 5; attempt++ {
				r := factoryDraftRequest(h, user, org, project, repo, factoryDraftFixture, true)
				if r.Code != 500 || attempt == 4 {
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
			t.Fatalf("concurrent admission %d: %s", r.Code, r.Body.String())
		}
		if receipt == "" {
			receipt = r.Body.String()
		} else if receipt != r.Body.String() {
			t.Fatal("inconsistent replay receipt")
		}
	}
	if created != 1 {
		t.Fatalf("created %d drafts", created)
	}
	// The same content in another tenant is a distinct draft.
	other := factoryDraftRequest(h, "b0000000-0000-4000-8000-000000000002", "b0000000-0000-4000-8000-000000000001", "b0000000-0000-4000-8000-000000000003", "b0000000-0000-4000-8000-000000000004", factoryDraftFixture, true)
	if other.Code != 201 || other.Body.String() == receipt {
		t.Fatalf("other tenant: %d %s", other.Code, other.Body.String())
	}
	// Changed exact bytes are a distinct revision, not an overwritten draft.
	revision := factoryDraftRequest(h, user, org, project, repo, factoryDraftFixture+" ", true)
	if revision.Code != 201 || revision.Body.String() == receipt {
		t.Fatalf("new revision: %d %s", revision.Code, revision.Body.String())
	}
	for table, want := range map[string]int{"factory_specification_drafts": 3, "factory_specification_tasks": 6, "tasks": 0} {
		var n int
		if e := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); e != nil || n != want {
			t.Fatalf("%s: %d %v", table, n, e)
		}
	}
}

func TestFactoryDraftConcurrentReplaySQLite(t *testing.T) {
	checkDraftConcurrentReplay(t, factoryDraftDB(t))
}

func TestFactoryDraftConcurrentReplayPostgres(t *testing.T) {
	raw := os.Getenv("FACTORY_DRAFT_TEST_POSTGRES_URL")
	if raw == "" {
		t.Skip("requires explicitly provisioned local disposable PostgreSQL")
	}
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() != "127.0.0.1" || u.Path != "/factory_draft_test" {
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
	checkDraftConcurrentReplay(t, db)
}
