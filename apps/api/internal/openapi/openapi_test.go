package openapi

import "testing"

func TestWorkspaceEventStreamSpecIsAuthenticatedAndTenantScoped(t *testing.T) {
	item, ok := buildPaths()["/api/v1/workspaces/events"]
	if !ok || item.Get == nil {
		t.Fatal("workspace event route missing from OpenAPI")
	}
	op := item.Get
	if op.OperationID != "streamWorkspaceEvents" {
		t.Fatalf("operationId = %q", op.OperationID)
	}
	if len(op.Security) == 0 {
		t.Fatal("workspace event route must require bearer authentication")
	}
	if _, ok := op.Security[0]["bearerAuth"]; !ok {
		t.Fatal("workspace event route must require bearer authentication")
	}
	if len(op.Parameters) != 1 || op.Parameters[0].Name != "Last-Event-ID" || op.Parameters[0].In != "header" {
		t.Fatalf("resume parameter = %#v", op.Parameters)
	}
	if _, ok := op.Responses["200"]; !ok {
		t.Fatal("missing SSE success response")
	}
	for _, code := range []string{"400", "401", "403", "503"} {
		if _, ok := op.Responses[code]; !ok {
			t.Errorf("missing documented response %s", code)
		}
	}
}
