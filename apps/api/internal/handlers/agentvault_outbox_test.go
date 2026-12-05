package handlers

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentvaultclient "github.com/ai-dev-control-plane/api/internal/agentvault"
	_ "github.com/mattn/go-sqlite3"
)

func TestTaskOutboxAtomicAndProjectBound(t *testing.T) {
	const project = "11111111-1111-4111-8111-111111111111"
	const repo = "44444444-4444-4444-8444-444444444444"
	const foreignRepo = "55555555-5555-4555-8555-555555555555"
	const sensitive = "synthetic-secret-never-export"
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "fixture.db")+"?_foreign_keys=on")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	schema, err := os.ReadFile("../../../../packages/db/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(string(schema)); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSERT INTO organizations(id,name,slug) VALUES ('org','org','org')",
		"INSERT INTO users(id,organization_id,email) VALUES ('user','org','fixture@example.test')",
		"INSERT INTO projects(id,organization_id,name,slug) VALUES ('" + project + "','org','project','project'),('foreign','org','foreign','foreign')",
		"INSERT INTO repositories(id,project_id,owner,name,full_name,clone_url) VALUES ('" + repo + "','" + project + "','fixture','repo','fixture/repo','https://example.test/repo'),('" + foreignRepo + "','foreign','fixture','foreign','fixture/foreign','https://example.test/foreign')",
	} {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	captures := make(chan string, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		b, _ := json.Marshal(payload)
		captures <- string(b)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"path": fmt.Sprintf("00-inbox/ext_%x.md", sha256.Sum256([]byte(payload["external_id"].(string))))})
	}))
	defer srv.Close()
	client := agentvaultclient.NewScopedClient(srv.URL, "fixture-token", project, "factory")
	h := NewHandler(db, slog.Default()).WithAgentVault(client)
	opts := createTaskOptions{ProjectID: project, RepositoryID: repo, CreatedBy: "user", Source: "dev_plan_brief", Title: sensitive, Description: sensitive, Spec: json.RawMessage(`{"secret":"synthetic-secret-never-export"}`)}
	task, err := h.insertTask(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-captures:
		t.Fatal("network I/O in task insert")
	default:
	}
	var n int
	if err = db.QueryRow("SELECT count(*) FROM agentvault_outbox WHERE task_id=$1 AND source='dev-plan'", task.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("receipt not atomically inserted: %d %v", n, err)
	}
	box := agentvaultclient.NewOutbox(db, client)
	if worked, err := box.DeliverOne(t.Context(), time.Now().Add(time.Second)); !worked || err != nil {
		t.Fatalf("delivery %v %v", worked, err)
	}
	select {
	case payload := <-captures:
		if strings.Contains(payload, sensitive) || !strings.Contains(payload, task.ID) {
			t.Fatal("unsafe payload")
		}
	default:
		t.Fatal("no delivery")
	}
	opts.RepositoryID = foreignRepo
	if _, err = h.insertTask(t.Context(), opts); err == nil {
		t.Fatal("foreign repository admitted")
	}
	opts.RepositoryID = repo
	if _, err = db.Exec("DROP TABLE agentvault_outbox"); err != nil {
		t.Fatal(err)
	}
	if _, err = h.insertTask(t.Context(), opts); err == nil {
		t.Fatal("task committed without required outbox")
	}
	if err = db.QueryRow("SELECT count(*) FROM tasks").Scan(&n); err != nil || n != 1 {
		t.Fatalf("task not rolled back: %d %v", n, err)
	}
}
