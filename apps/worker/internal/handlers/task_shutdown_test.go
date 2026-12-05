package handlers

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/runtimes"
	"github.com/nats-io/nats.go"
)

type cancelProvisionProvider struct {
	fakeRuntimeProvider
	entered chan struct{}
}

func (p *cancelProvisionProvider) CreateWorkspace(ctx context.Context, _ runtimes.CreateRequest) (*runtimes.Session, error) {
	close(p.entered)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestApprovalCancellationReleasesClaim(t *testing.T) {
	db := setupTaskHandlerDB(t)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	insertApprovedTaskFixture(t, db)
	p := &cancelProvisionProvider{entered: make(chan struct{})}
	h := NewTaskHandler(db, slog.Default()).WithRuntimeProvider(p, "local")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- h.HandleTaskApprovedContext(ctx, &nats.Msg{Data: []byte(`{"task_id":"task-1","status":"approved"}`)})
	}()
	select {
	case <-p.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("provision not entered")
	}
	var status string
	var workspace sql.NullString
	if err := db.QueryRow("SELECT status,workspace_id FROM tasks WHERE id='task-1'").Scan(&status, &workspace); err != nil || status != "running" || workspace.Valid {
		t.Fatalf("claim not committed: %s %v %v", status, workspace, err)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected cancellation: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("approval did not settle")
	}
	if err := db.QueryRow("SELECT status,workspace_id FROM tasks WHERE id='task-1'").Scan(&status, &workspace); err != nil || status != "approved" || workspace.Valid {
		t.Fatalf("claim stranded: %s %v %v", status, workspace, err)
	}
	var runs int
	if err := db.QueryRow("SELECT COUNT(*) FROM agent_runs").Scan(&runs); err != nil || runs != 0 {
		t.Fatalf("unexpected runs: %d %v", runs, err)
	}
	// Redelivery after shutdown may legitimately start the initial run.
	h.WithRuntimeProvider(&fakeRuntimeProvider{baseSHA: "0123456789abcdef0123456789abcdef01234567"}, "local")
	if err := h.HandleTaskApproved(&nats.Msg{Data: []byte(`{"task_id":"task-1","status":"approved"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM agent_runs").Scan(&runs); err != nil || runs != 1 {
		t.Fatalf("expected one initial run: %d %v", runs, err)
	}
}
