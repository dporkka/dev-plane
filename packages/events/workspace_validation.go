package events

import (
	"fmt"
	"regexp"
	"time"
	"unicode/utf8"
)

const (
	WorkspaceEventProtocol       = "factory.workspace.v1"
	WorkspaceAgentProtocol       = "factory.agent.v1"
	workspaceAgentStateCancelled = "cancelled" //nolint:misspell // Stable serialized state spelling.
)

var workspaceSubjectToken = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func workspaceSubject(organizationID, action string) (string, error) {
	if !workspaceSubjectToken.MatchString(organizationID) {
		return "", fmt.Errorf("organization ID is not a safe NATS subject token")
	}
	return "workspaces." + organizationID + "." + action, nil
}

func (e WorkspaceEvent) Validate() error {
	if e.Protocol != WorkspaceEventProtocol {
		return fmt.Errorf("unsupported workspace event protocol %q", e.Protocol)
	}
	if e.EventID == "" || e.OrganizationID == "" || e.WorkspaceID == "" {
		return fmt.Errorf("event_id, organization_id, and workspace_id are required")
	}
	if !withinSchemaLength(e.EventID, 128) || !withinSchemaLength(e.OrganizationID, 128) || !withinSchemaLength(e.ActorID, 128) || !withinSchemaLength(e.ProjectID, 128) || !withinSchemaLength(e.WorkspaceID, 128) || !withinSchemaLength(e.Label, 256) || !withinSchemaLength(e.WorkingDirectory, 4096) || !withinSchemaLength(e.Status, 32) {
		return fmt.Errorf("workspace event string field exceeds its schema length limit")
	}
	if _, err := WorkspaceCreatedSubject(e.OrganizationID); err != nil {
		return err
	}
	switch e.Backend {
	case "herdr", "tmux", "zellij":
	default:
		return fmt.Errorf("unsupported workspace backend %q", e.Backend)
	}
	switch e.Action {
	case "created", "closed":
	default:
		return fmt.Errorf("unsupported workspace action %q", e.Action)
	}
	if _, err := time.Parse(time.RFC3339Nano, e.OccurredAt); err != nil {
		return fmt.Errorf("invalid workspace event timestamp: %w", err)
	}
	return nil
}

func (e WorkspaceAgentStateEvent) Validate() error {
	if e.Protocol != WorkspaceAgentProtocol {
		return fmt.Errorf("unsupported agent event protocol %q", e.Protocol)
	}
	if e.EventID == "" || e.OrganizationID == "" || e.WorkspaceID == "" || e.AgentID == "" {
		return fmt.Errorf("event_id, organization_id, workspace_id, and agent_id are required")
	}
	if !withinSchemaLength(e.EventID, 128) || !withinSchemaLength(e.OrganizationID, 128) || !withinSchemaLength(e.ActorID, 128) || !withinSchemaLength(e.WorkspaceID, 128) || !withinSchemaLength(e.AgentID, 128) || !withinSchemaLength(e.Activity, 128) {
		return fmt.Errorf("workspace agent event string field exceeds its schema length limit")
	}
	if _, err := WorkspaceAgentStateSubject(e.OrganizationID); err != nil {
		return err
	}
	if e.Sequence == 0 {
		return fmt.Errorf("agent event sequence must be greater than zero")
	}
	if !validWorkspaceAgentState(e.State) {
		return fmt.Errorf("unsupported agent state %q", e.State)
	}
	if e.PreviousState != "" && !validWorkspaceAgentState(e.PreviousState) {
		return fmt.Errorf("unsupported previous agent state %q", e.PreviousState)
	}
	if e.PreviousState == "" && e.State != "starting" {
		return fmt.Errorf("initial agent state must be starting")
	}
	if e.PreviousState != "" && !validWorkspaceAgentTransition(e.PreviousState, e.State) {
		return fmt.Errorf("invalid agent state transition %q -> %q", e.PreviousState, e.State)
	}
	if _, err := time.Parse(time.RFC3339Nano, e.OccurredAt); err != nil {
		return fmt.Errorf("invalid agent event timestamp: %w", err)
	}
	return nil
}

func validWorkspaceAgentState(s string) bool {
	switch s {
	case "starting", "working", "waiting", "needs_approval", "completed", "failed", workspaceAgentStateCancelled:
		return true
	default:
		return false
	}
}

func validWorkspaceAgentTransition(from, to string) bool {
	switch from {
	case "starting":
		return to == "working" || to == "failed" || to == workspaceAgentStateCancelled
	case "working":
		return to == "waiting" || to == "needs_approval" || to == "completed" || to == "failed" || to == workspaceAgentStateCancelled
	case "waiting":
		return to == "working" || to == "needs_approval" || to == "failed" || to == workspaceAgentStateCancelled
	case "needs_approval":
		return to == "working" || to == "failed" || to == workspaceAgentStateCancelled
	default:
		return false
	}
}

func withinSchemaLength(value string, limit int) bool { return utf8.RuneCountInString(value) <= limit }
