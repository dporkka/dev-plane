package events

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestValidateWorkspaceCursorBindsSequenceToTenantAndPayload(t *testing.T) {
	created := WorkspaceEvent{
		Protocol: WorkspaceEventProtocol, EventID: "event-a1",
		OrganizationID: "org-a", WorkspaceID: "ws-a1",
		Backend: "herdr", Action: WorkspaceCreated,
		OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	createdJSON, err := json.Marshal(created)
	if err != nil {
		t.Fatal(err)
	}
	createdSubject, err := WorkspaceCreatedSubject("org-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := validateWorkspaceCursor("org-a", createdSubject, createdJSON); err != nil {
		t.Fatalf("valid created cursor rejected: %v", err)
	}

	agent := WorkspaceAgentStateEvent{
		Protocol: WorkspaceAgentProtocol, EventID: "event-agent-1",
		OrganizationID: "org-a", WorkspaceID: "ws-a1", AgentID: "agent-a1",
		Sequence: 1, State: "starting", OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	agentJSON, err := json.Marshal(agent)
	if err != nil {
		t.Fatal(err)
	}
	agentSubject, err := WorkspaceAgentStateSubject("org-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := validateWorkspaceCursor("org-a", agentSubject, agentJSON); err != nil {
		t.Fatalf("valid agent cursor rejected: %v", err)
	}

	otherTenantSubject, err := WorkspaceCreatedSubject("org-b")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		org     string
		subject string
		data    []byte
	}{
		{"foreign subject", "org-a", otherTenantSubject, createdJSON},
		{"foreign payload", "org-a", createdSubject, func() []byte { e := created; e.OrganizationID = "org-b"; b, _ := json.Marshal(e); return b }()},
		{"subject action mismatch", "org-a", subjectForTestClosed(t, "org-a"), createdJSON},
		{"malformed payload", "org-a", createdSubject, []byte("not-json")},
		{"unknown subject", "org-a", "workspaces.org-a.private", createdJSON},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateWorkspaceCursor(tc.org, tc.subject, tc.data); !errors.Is(err, ErrWorkspaceCursorInvalid) {
				t.Fatalf("error = %v, want ErrWorkspaceCursorInvalid", err)
			}
		})
	}
}

func subjectForTestClosed(t *testing.T, org string) string {
	t.Helper()
	subject, err := WorkspaceClosedSubject(org)
	if err != nil {
		t.Fatal(err)
	}
	return subject
}

func TestWorkspaceCursorRejectsUnsafeOrganization(t *testing.T) {
	if err := validateWorkspaceCursor("org.*", "workspaces.org.*.created", []byte("{}")); err == nil {
		t.Fatal("unsafe tenant token accepted")
	}
}
