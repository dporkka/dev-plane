package events

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWorkspaceCursorIsBoundToAuthenticatedTenantAndPayload(t *testing.T) {
	workspace := WorkspaceEvent{
		Protocol: WorkspaceEventProtocol, EventID: "evt-1", OrganizationID: "org-123",
		WorkspaceID: "ws-1", Backend: "tmux", Action: WorkspaceCreated,
		OccurredAt: "2026-12-06T20:00:00Z",
	}
	workspaceData, _ := json.Marshal(workspace)
	if err := validateWorkspaceCursor("org-123", "workspaces.org-123.created", workspaceData); err != nil {
		t.Fatalf("valid tenant cursor rejected: %v", err)
	}
	agent := WorkspaceAgentStateEvent{
		Protocol: WorkspaceAgentProtocol, EventID: "evt-2", OrganizationID: "org-123",
		WorkspaceID: "ws-1", AgentID: "agent-1", Sequence: 1, State: "starting",
		OccurredAt: "2026-12-06T20:00:00Z",
	}
	agentData, _ := json.Marshal(agent)
	if err := validateWorkspaceCursor("org-123", "workspaces.org-123.agent.state", agentData); err != nil {
		t.Fatalf("valid agent cursor rejected: %v", err)
	}
	for _, tc := range []struct {
		subject string
		data    []byte
	}{
		{"workspaces.org-999.created", workspaceData},
		{"workspaces.org-1234.created", workspaceData},
		{"tasks.completed", workspaceData},
		{"workspaces.org-123.created", []byte("not-json")},
		{"workspaces.org-123.created", []byte(`{"protocol":"factory.workspace.v1","event_id":"e","organization_id":"org-999","workspace_id":"w","backend":"tmux","action":"created","occurred_at":"2026-12-06T20:00:00Z"}`)},
		{"workspaces.org-123.closed", workspaceData},
	} {
		if err := validateWorkspaceCursor("org-123", tc.subject, tc.data); err == nil {
			t.Errorf("invalid or cross-tenant cursor subject %q accepted", tc.subject)
		}
	}
}

func TestWorkspaceSubjectsAreTenantScopedAndRejectNATSWildcards(t *testing.T) {
	created, err := WorkspaceCreatedSubject("org-123")
	if err != nil {
		t.Fatal(err)
	}
	if created != "workspaces.org-123.created" {
		t.Fatalf("created subject = %q", created)
	}
	closed, err := WorkspaceClosedSubject("org-123")
	if err != nil {
		t.Fatal(err)
	}
	if closed != "workspaces.org-123.closed" {
		t.Fatalf("closed subject = %q", closed)
	}
	agent, err := WorkspaceAgentStateSubject("org-123")
	if err != nil {
		t.Fatal(err)
	}
	if agent != "workspaces.org-123.agent.state" {
		t.Fatalf("agent subject = %q", agent)
	}
	for _, invalid := range []string{"", "org.*", "org.>", "org space", "org.1"} {
		if _, err := WorkspaceCreatedSubject(invalid); err == nil {
			t.Errorf("unsafe organization subject token %q accepted", invalid)
		}
	}
}

func TestWorkspaceEventValidationEnforcesSchemaCharacterLimits(t *testing.T) {
	base := WorkspaceEvent{Protocol: WorkspaceEventProtocol, EventID: "e", OrganizationID: "org-1", WorkspaceID: "w", Backend: "tmux", Action: "created", OccurredAt: "2026-12-06T20:00:00Z"}
	for _, mutate := range []func(*WorkspaceEvent){
		func(e *WorkspaceEvent) { e.EventID = strings.Repeat("é", 129) },
		func(e *WorkspaceEvent) { e.ActorID = strings.Repeat("a", 129) },
		func(e *WorkspaceEvent) { e.ProjectID = strings.Repeat("p", 129) },
		func(e *WorkspaceEvent) { e.WorkspaceID = strings.Repeat("w", 129) },
		func(e *WorkspaceEvent) { e.Label = strings.Repeat("l", 257) },
		func(e *WorkspaceEvent) { e.WorkingDirectory = strings.Repeat("/", 4097) },
		func(e *WorkspaceEvent) { e.Status = strings.Repeat("s", 33) },
	} {
		event := base
		mutate(&event)
		if err := event.Validate(); err == nil {
			t.Fatal("overlong event field unexpectedly accepted")
		}
	}
}

func TestWorkspaceAgentEventValidationEnforcesSchemaCharacterLimits(t *testing.T) {
	base := WorkspaceAgentStateEvent{Protocol: WorkspaceAgentProtocol, EventID: "e", OrganizationID: "org-1", WorkspaceID: "w", AgentID: "a", Sequence: 1, State: "starting", OccurredAt: "2026-12-06T20:00:00Z"}
	for _, mutate := range []func(*WorkspaceAgentStateEvent){
		func(e *WorkspaceAgentStateEvent) { e.EventID = strings.Repeat("é", 129) },
		func(e *WorkspaceAgentStateEvent) { e.ActorID = strings.Repeat("a", 129) },
		func(e *WorkspaceAgentStateEvent) { e.WorkspaceID = strings.Repeat("w", 129) },
		func(e *WorkspaceAgentStateEvent) { e.AgentID = strings.Repeat("a", 129) },
		func(e *WorkspaceAgentStateEvent) { e.Activity = strings.Repeat("x", 129) },
	} {
		event := base
		mutate(&event)
		if err := event.Validate(); err == nil {
			t.Fatal("overlong agent field unexpectedly accepted")
		}
	}
}

func TestWorkspaceEventValidation(t *testing.T) {
	valid := WorkspaceEvent{
		Protocol: WorkspaceEventProtocol, EventID: "evt-1", OrganizationID: "org-1",
		WorkspaceID: "ws-1", Backend: "tmux", Action: "created",
		OccurredAt: "2026-12-06T20:00:00Z",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid event rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*WorkspaceEvent)
	}{
		{"wrong protocol", func(e *WorkspaceEvent) { e.Protocol = "factory.workspace.v0" }},
		{"missing tenant", func(e *WorkspaceEvent) { e.OrganizationID = "" }},
		{"missing workspace", func(e *WorkspaceEvent) { e.WorkspaceID = "" }},
		{"invalid backend", func(e *WorkspaceEvent) { e.Backend = "ssh" }},
		{"invalid action", func(e *WorkspaceEvent) { e.Action = "focused" }},
		{"invalid time", func(e *WorkspaceEvent) { e.OccurredAt = "yesterday" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			event := valid
			tc.mutate(&event)
			if err := event.Validate(); err == nil {
				t.Fatal("Validate unexpectedly succeeded")
			}
		})
	}
}

func TestWorkspaceAgentEventValidationDoesNotTurnApprovalIntoAuthorization(t *testing.T) {
	valid := WorkspaceAgentStateEvent{
		Protocol: WorkspaceAgentProtocol, EventID: "evt-2", OrganizationID: "org-1",
		WorkspaceID: "ws-1", AgentID: "agent-1", Sequence: 2,
		PreviousState: "working", State: "needs_approval", OccurredAt: "2026-12-06T20:00:00Z",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid needs_approval observation rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*WorkspaceAgentStateEvent)
	}{
		{"missing tenant", func(e *WorkspaceAgentStateEvent) { e.OrganizationID = "" }},
		{"missing sequence", func(e *WorkspaceAgentStateEvent) { e.Sequence = 0 }},
		{"invalid state", func(e *WorkspaceAgentStateEvent) { e.State = "approved" }},
		{"terminal reopen", func(e *WorkspaceAgentStateEvent) { e.PreviousState = "completed"; e.State = "working" }},
		{"invalid time", func(e *WorkspaceAgentStateEvent) { e.OccurredAt = "not-a-date" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			event := valid
			tc.mutate(&event)
			if err := event.Validate(); err == nil {
				t.Fatal("Validate unexpectedly succeeded")
			}
		})
	}
}
