package events

import "encoding/json"

// Task event subject constants.
const (
	TaskCreated   = "tasks.created"
	TaskUpdated   = "tasks.updated"
	TaskApproved  = "tasks.approved"
	TaskStarted   = "tasks.started"
	TaskCompleted = "tasks.completed"
	TaskFailed    = "tasks.failed"
	TaskCancelled = "tasks.cancelled"
)

// Agent event subject constants.
const (
	AgentRunStarted    = "agents.run.started"
	AgentRunCompleted  = "agents.run.completed"
	AgentRunFailed     = "agents.run.failed"
	AgentRunCancelled  = "agents.run.cancelled"
	AgentStepCreated   = "agents.step.created"
	AgentStepCompleted = "agents.step.completed"
	AgentStepFailed    = "agents.step.failed"
)

// Run event subject constants.
const (
	RunTriggered = "runs.triggered"
	RunAssigned  = "runs.assigned"
	RunFinished  = "runs.finished"
)

// Webhook event subject constants.
const (
	WebhookReceived  = "webhooks.received"
	WebhookProcessed = "webhooks.processed"
	WebhookFailed    = "webhooks.failed"
)

// Audit event subject constants.
const (
	AuditActionLogged = "audit.action.logged"
)

// Review event subject constants.
const (
	ReviewTriggered = "review.triggered"
	ReviewCompleted = "review.completed"
)

// Approval event subject constants.
const (
	ApprovalRequested = "approval.requested"
	ApprovalApproved  = "approval.approved"
	ApprovalRejected  = "approval.rejected"
)

// PR event subject constants.
const (
	PRCreated = "pr.created"
	PRMerged  = "pr.merged"
)

// Deploy event subject constants.
const (
	DeployTriggered = "deploy.triggered"
	DeployStarted   = "deploy.started"
	DeploySucceeded = "deploy.succeeded"
	DeployFailed    = "deploy.failed"
)

// Workspace event subject constants. These use their own limits-retained
// stream so dashboard and operator consumers can independently observe them.
const (
	WorkspaceCreated    = "created"
	WorkspaceClosed     = "closed"
	WorkspaceAgentState = "agent.state"
)

// Workspace subjects carry the organization token so NATS permissions can
// restrict each consumer before application-level tenant validation.
func WorkspaceEventSubjectPattern(organizationID string) (string, error) {
	if _, err := WorkspaceCreatedSubject(organizationID); err != nil {
		return "", err
	}
	return "workspaces." + organizationID + ".>", nil
}

func WorkspaceCreatedSubject(organizationID string) (string, error) {
	return workspaceSubject(organizationID, WorkspaceCreated)
}
func WorkspaceClosedSubject(organizationID string) (string, error) {
	return workspaceSubject(organizationID, WorkspaceClosed)
}
func WorkspaceAgentStateSubject(organizationID string) (string, error) {
	return workspaceSubject(organizationID, WorkspaceAgentState)
}

// TaskEvent is the payload for task lifecycle events.
type TaskEvent struct {
	TaskID    string          `json:"task_id"`
	Status    string          `json:"status"`
	ProjectID string          `json:"project_id"`
	ActorID   string          `json:"actor_id,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

// AgentRunEvent is the payload for agent run lifecycle events.
type AgentRunEvent struct {
	RunID     string          `json:"run_id"`
	TaskID    string          `json:"task_id"`
	AgentRole string          `json:"agent_role"`
	Status    string          `json:"status"`
	Data      json.RawMessage `json:"data,omitempty"`
}

// AgentStepEvent is the payload for agent step events.
type AgentStepEvent struct {
	StepID   string          `json:"step_id"`
	RunID    string          `json:"run_id"`
	TaskID   string          `json:"task_id"`
	StepType string          `json:"step_type"`
	Status   string          `json:"status"`
	Data     json.RawMessage `json:"data,omitempty"`
}

// WebhookEvent is the payload for incoming webhook events.
type WebhookEvent struct {
	Source       string          `json:"source"` // github, linear, slack, etc.
	EventType    string          `json:"event_type"`
	DeliveryID   string          `json:"delivery_id"`
	RepositoryID string          `json:"repository_id,omitempty"`
	Payload      json.RawMessage `json:"payload"`
	Signature    string          `json:"signature,omitempty"`
}

// AuditEvent is the payload for audit log events.
type AuditEvent struct {
	OrganizationID string          `json:"organization_id"`
	ActorType      string          `json:"actor_type"`
	ActorID        string          `json:"actor_id,omitempty"`
	Action         string          `json:"action"`
	ResourceType   string          `json:"resource_type"`
	ResourceID     string          `json:"resource_id,omitempty"`
	Details        json.RawMessage `json:"details,omitempty"`
	IPAddress      string          `json:"ip_address,omitempty"`
}

// RunEvent is the payload for background run events.
type RunEvent struct {
	RunID    string          `json:"run_id"`
	TaskID   string          `json:"task_id"`
	Status   string          `json:"status"`
	WorkerID string          `json:"worker_id,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
}

// WorkspaceEvent is the payload for interactive workspace lifecycle events.
// EventID is stable for consumer deduplication. This is an observation, not an
// authorization grant; consumers must consult policy before privileged work.
type WorkspaceEvent struct {
	Protocol         string `json:"protocol"`
	EventID          string `json:"event_id"`
	OrganizationID   string `json:"organization_id"`
	ActorID          string `json:"actor_id,omitempty"`
	ProjectID        string `json:"project_id,omitempty"`
	WorkspaceID      string `json:"workspace_id"`
	Backend          string `json:"backend"`
	Action           string `json:"action"`
	Label            string `json:"label,omitempty"`
	WorkingDirectory string `json:"working_directory,omitempty"`
	Status           string `json:"status,omitempty"`
	OccurredAt       string `json:"occurred_at"`
}

// WorkspaceAgentStateEvent mirrors factory.agent.v1 observations. The
// needs_approval state never implies that an approval has been granted.
type WorkspaceAgentStateEvent struct {
	Protocol       string `json:"protocol"`
	EventID        string `json:"event_id"`
	OrganizationID string `json:"organization_id"`
	ActorID        string `json:"actor_id,omitempty"`
	WorkspaceID    string `json:"workspace_id"`
	AgentID        string `json:"agent_id"`
	Sequence       uint64 `json:"sequence"`
	PreviousState  string `json:"previous_state,omitempty"`
	State          string `json:"state"`
	Activity       string `json:"activity,omitempty"`
	OccurredAt     string `json:"occurred_at"`
}

// DeployEvent is the payload for deployment lifecycle events.
type DeployEvent struct {
	DeploymentID string          `json:"deployment_id"`
	TaskID       string          `json:"task_id"`
	Environment  string          `json:"environment"`
	Ref          string          `json:"ref"`
	Status       string          `json:"status"`
	URL          string          `json:"url,omitempty"`
	Provider     string          `json:"provider,omitempty"`
	Data         json.RawMessage `json:"data,omitempty"`
}
