package agentrunner

import (
	"context"
	"github.com/ai-dev-control-plane/models"
	"github.com/ai-dev-control-plane/runtimes"
	"testing"
	"time"
)

func TestLocalAdmissionRejectsWorkspaceRuntimeOrIdentityChange(t *testing.T) {
	ctx := runtimes.WithLocalWorkspaceAdmission(context.Background(), "run-1", "workspace-1")
	r := &Runner{}
	now := time.Now()
	for _, ws := range []*models.Workspace{
		nil,
		{ID: "workspace-1", RuntimeProvider: "docker"},
		{ID: "different", RuntimeProvider: "local"},
		{ID: "workspace-1", RuntimeProvider: "local", DeletedAt: &now},
		{ID: "workspace-1", RuntimeProvider: "unprovisioned"},
	} {
		if _, _, err := r.runtimeProviderForWorkspace(ctx, ws); err == nil {
			t.Fatalf("invalid workspace admitted: %+v", ws)
		}
	}
	if provider, _, err := r.runtimeProviderForWorkspace(ctx, &models.Workspace{ID: "workspace-1", RuntimeProvider: "local"}); err != nil || provider != nil {
		t.Fatalf("valid local runtime rejected: %v %v", provider, err)
	}
}
