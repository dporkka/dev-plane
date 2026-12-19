package agentexecutor

import (
	"context"
	"github.com/ai-dev-control-plane/runtimes"
	"testing"
)

func TestLocalAdmissionRejectsExternalBackend(t *testing.T) {
	db := setupDispatchDB(t, `{"execution":{"backend":"agent_runtime"}}`)
	defer db.Close()
	legacy := &fakeLegacyRunBackend{}
	external := &fakeExternalRunBackend{}
	e := &Executor{db: db, legacy: legacy, external: external}
	ctx := runtimes.WithLocalWorkspaceAdmission(context.Background(), "run-1", "workspace-1")
	if err := e.ExecuteRun(ctx, "run-1"); err == nil || legacy.runID != "" || external.runID != "" {
		t.Fatalf("foreign backend launched: %v", err)
	}
}
