package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/lib/pq"
)

// Explicitly opt in using a disposable PostgreSQL server. A dedicated schema
// isolates concurrent sessions; never point this variable at production.
func TestSchedulerAdmissionPostgresConcurrentLimits(t *testing.T) {
	dsn := os.Getenv("POSTGRES_ADMISSION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		t.Fatal("expected PostgreSQL test URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("admission_test_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+pq.QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.ExecContext(context.Background(), "DROP SCHEMA "+pq.QuoteIdentifier(schema)+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()
	db, err := sql.Open("postgres", parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(4)
	if _, err := db.ExecContext(ctx, `
 CREATE TABLE tasks(id TEXT PRIMARY KEY, repository_id TEXT NOT NULL, deleted_at TIMESTAMPTZ);
 CREATE TABLE agent_runs(id TEXT PRIMARY KEY, task_id TEXT NOT NULL REFERENCES tasks(id), status TEXT NOT NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT now());
 INSERT INTO tasks(id,repository_id) VALUES ('task-a','repo'),('task-b','repo');
 INSERT INTO agent_runs(id,task_id,status) VALUES ('run-a','task-a','queued'),('run-b','task-a','queued');
 `); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, taskB string
		limit       int
	}{
		{"duplicate_task", "task-a", 4}, {"repository_cap", "task-b", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.ExecContext(ctx, "UPDATE agent_runs SET task_id=$1 WHERE id='run-b'", tc.taskB); err != nil {
				t.Fatal(err)
			}
			admission := NewSchedulerAdmission(db, SchedulerCapacity{MaxParallel: tc.limit})
			for i := 0; i < 16; i++ {
				if _, err := db.ExecContext(ctx, "UPDATE agent_runs SET status='queued'"); err != nil {
					t.Fatal(err)
				}
				type result struct {
					allowed bool
					reason  string
					err     error
				}
				results := make(chan result, 2)
				start := make(chan struct{})
				for _, id := range []string{"run-a", "run-b"} {
					go func(id string) {
						<-start
						ok, reason, err := admission.claimRunWithLimits(ctx, id)
						results <- result{ok, reason, err}
					}(id)
				}
				close(start)
				wins := 0
				for j := 0; j < 2; j++ {
					r := <-results
					if r.err != nil {
						var pg *pq.Error
						if !errors.As(r.err, &pg) || pg.Code != "40001" {
							t.Fatal(r.err)
						}
						continue
					}
					if r.allowed {
						wins++
						continue
					}
					if r.reason != "task-already-active" && r.reason != "repository-parallel-capacity" {
						t.Fatalf("unexpected denial %q", r.reason)
					}
				}
				var active int
				if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM agent_runs WHERE status='admitting'").Scan(&active); err != nil {
					t.Fatal(err)
				}
				if wins != 1 || active != 1 {
					t.Fatalf("round %d: wins=%d active=%d", i, wins, active)
				}
			}
		})
	}
}
