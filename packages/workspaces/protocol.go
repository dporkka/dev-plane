// Package workspaces defines the versioned interactive-workspace contract used by
// the development control plane. It deliberately does not provision containers:
// packages/runtimes owns isolated execution environments.
package workspaces

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"time"
	"unicode/utf8"
)

const ProtocolAgentEventV1 = "factory.agent.v1"

type BackendKind string

const (
	BackendAuto   BackendKind = "auto"
	BackendHerdr  BackendKind = "herdr"
	BackendTmux   BackendKind = "tmux"
	BackendZellij BackendKind = "zellij"
)

type Mode string

const (
	ModeInteractive Mode = "interactive"
	ModeHeadless    Mode = "headless"
)

type Capability string

const (
	CapabilityInteractive  Capability = "interactive"
	CapabilityHeadless     Capability = "headless"
	CapabilityPersistent   Capability = "persistent_sessions"
	CapabilityRemoteAttach Capability = "remote_attach"
)

type WorkspaceStatus string

const (
	WorkspaceReady   WorkspaceStatus = "ready"
	WorkspaceActive  WorkspaceStatus = "active"
	WorkspaceClosing WorkspaceStatus = "closing"
	WorkspaceClosed  WorkspaceStatus = "closed"
	WorkspaceFailed  WorkspaceStatus = "failed"
)

type CreateRequest struct {
	Key              string      `json:"key"`
	Label            string      `json:"label"`
	WorkingDirectory string      `json:"working_directory"`
	RepositoryID     string      `json:"repository_id,omitempty"`
	Backend          BackendKind `json:"backend,omitempty"`
	Mode             Mode        `json:"mode"`
}

type Workspace struct {
	ID               string          `json:"id"`
	Backend          BackendKind     `json:"backend"`
	Key              string          `json:"key"`
	Label            string          `json:"label"`
	WorkingDirectory string          `json:"working_directory"`
	Status           WorkspaceStatus `json:"status"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

type AgentState string

const (
	AgentStateStarting      AgentState = "starting"
	AgentStateWorking       AgentState = "working"
	AgentStateWaiting       AgentState = "waiting"
	AgentStateNeedsApproval AgentState = "needs_approval"
	AgentStateCompleted     AgentState = "completed"
	AgentStateFailed        AgentState = "failed"
	AgentStateCancelled     AgentState = "cancelled" //nolint:misspell // Stable serialized agent state; changing the spelling breaks the wire contract.
)

// AgentEvent is an observation, never an authorization grant. Consumers must
// consult the policy engine before acting on an approval-sensitive event.
type AgentEvent struct {
	Protocol      string     `json:"protocol"`
	EventID       string     `json:"event_id"`
	WorkspaceID   string     `json:"workspace_id"`
	AgentID       string     `json:"agent_id"`
	Sequence      uint64     `json:"sequence"`
	PreviousState AgentState `json:"previous_state,omitempty"`
	State         AgentState `json:"state"`
	Activity      string     `json:"activity,omitempty"`
	OccurredAt    time.Time  `json:"occurred_at"`
}

var workspaceKeyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)

func (r CreateRequest) Validate() error {
	if !workspaceKeyPattern.MatchString(r.Key) {
		return errors.New("workspace key must match [A-Za-z0-9][A-Za-z0-9._-]{0,62}")
	}
	if r.Label == "" {
		return errors.New("workspace label is required")
	}
	if !filepath.IsAbs(r.WorkingDirectory) {
		return errors.New("working directory must be an absolute path")
	}
	if r.Mode != ModeInteractive && r.Mode != ModeHeadless {
		return fmt.Errorf("unsupported workspace mode %q", r.Mode)
	}
	if r.Backend != "" && r.Backend != BackendAuto && !isKnownBackend(r.Backend) {
		return fmt.Errorf("unsupported workspace backend %q", r.Backend)
	}
	return nil
}

func (e AgentEvent) Validate() error {
	if e.Protocol != ProtocolAgentEventV1 {
		return fmt.Errorf("unsupported agent event protocol %q", e.Protocol)
	}
	if e.EventID == "" || e.WorkspaceID == "" || e.AgentID == "" {
		return errors.New("event ID, workspace ID, and agent ID are required")
	}
	if utf8.RuneCountInString(e.EventID) > 128 || utf8.RuneCountInString(e.WorkspaceID) > 128 || utf8.RuneCountInString(e.AgentID) > 128 || utf8.RuneCountInString(e.Activity) > 128 {
		return errors.New("agent event string field exceeds the 128-character schema limit")
	}
	if e.Sequence == 0 {
		return errors.New("event sequence must be greater than zero")
	}
	if !validAgentState(e.State) {
		return fmt.Errorf("unsupported agent state %q", e.State)
	}
	if e.PreviousState != "" && !validAgentState(e.PreviousState) {
		return fmt.Errorf("unsupported previous agent state %q", e.PreviousState)
	}
	if e.PreviousState != "" && !CanTransition(e.PreviousState, e.State) {
		return fmt.Errorf("invalid agent state transition %q -> %q", e.PreviousState, e.State)
	}
	if e.PreviousState == "" && e.State != AgentStateStarting {
		return fmt.Errorf("initial agent state must be %q, got %q", AgentStateStarting, e.State)
	}
	if e.OccurredAt.IsZero() {
		return errors.New("event occurrence timestamp is required")
	}
	return nil
}

// ValidateAfter checks an event against a previously accepted per-agent cursor.
// The caller persists lastSequence and lastState atomically with event handling;
// event-ID deduplication belongs in that same durable transaction.
func (e AgentEvent) ValidateAfter(lastSequence uint64, lastState AgentState) error {
	if err := e.Validate(); err != nil {
		return err
	}
	if e.Sequence != lastSequence+1 {
		return fmt.Errorf("agent event sequence %d does not follow %d", e.Sequence, lastSequence)
	}
	if e.PreviousState != lastState {
		return fmt.Errorf("agent event previous state %q does not match stored state %q", e.PreviousState, lastState)
	}
	return nil
}

// CanTransition validates an observed agent lifecycle transition. Terminal
// states cannot be reopened; retries must create a new agent identity.
func CanTransition(from, to AgentState) bool {
	switch from {
	case "":
		return to == AgentStateStarting
	case AgentStateStarting:
		return to == AgentStateWorking || to == AgentStateFailed || to == AgentStateCancelled
	case AgentStateWorking:
		return to == AgentStateWaiting || to == AgentStateNeedsApproval || to == AgentStateCompleted || to == AgentStateFailed || to == AgentStateCancelled
	case AgentStateWaiting:
		return to == AgentStateWorking || to == AgentStateNeedsApproval || to == AgentStateFailed || to == AgentStateCancelled
	case AgentStateNeedsApproval:
		return to == AgentStateWorking || to == AgentStateFailed || to == AgentStateCancelled
	default:
		return false
	}
}

func validAgentState(state AgentState) bool {
	switch state {
	case AgentStateStarting, AgentStateWorking, AgentStateWaiting, AgentStateNeedsApproval, AgentStateCompleted, AgentStateFailed, AgentStateCancelled:
		return true
	default:
		return false
	}
}

type Backend interface {
	Kind() BackendKind
	Capabilities() []Capability
	Ready(context.Context) error
	List(context.Context) ([]Workspace, error)
	Create(context.Context, CreateRequest) (Workspace, error)
	Focus(context.Context, string) error
	Close(context.Context, string) error
	// AttachCommand returns argv for a local terminal client; it must not execute
	// an interactive attach operation inside the control-plane API process.
	AttachCommand(workspaceID string) ([]string, error)
}

type Selection struct {
	Backend BackendKind
	Mode    Mode
}

type Registry struct {
	backends map[BackendKind]Backend
}

func NewRegistry(backends ...Backend) (*Registry, error) {
	registry := &Registry{backends: make(map[BackendKind]Backend, len(backends))}
	for _, backend := range backends {
		if backend == nil {
			return nil, errors.New("workspace backend cannot be nil")
		}
		kind := backend.Kind()
		if !isKnownBackend(kind) {
			return nil, fmt.Errorf("unknown workspace backend %q", kind)
		}
		if _, exists := registry.backends[kind]; exists {
			return nil, fmt.Errorf("duplicate workspace backend %q", kind)
		}
		registry.backends[kind] = backend
	}
	return registry, nil
}

// Select chooses an available backend. Auto selection never treats a failed
// explicitly requested backend as permission to fall back to another backend.
func (r *Registry) Select(ctx context.Context, selection Selection) (Backend, error) {
	if selection.Mode != ModeInteractive && selection.Mode != ModeHeadless {
		return nil, fmt.Errorf("unsupported workspace mode %q", selection.Mode)
	}
	if selection.Backend != "" && selection.Backend != BackendAuto {
		backend, exists := r.backends[selection.Backend]
		if !exists {
			return nil, fmt.Errorf("workspace backend %q is not registered", selection.Backend)
		}
		if !supportsMode(backend, selection.Mode) {
			return nil, fmt.Errorf("workspace backend %q does not support %q mode", selection.Backend, selection.Mode)
		}
		if err := backend.Ready(ctx); err != nil {
			return nil, fmt.Errorf("workspace backend %q unavailable: %w", selection.Backend, err)
		}
		return backend, nil
	}

	var preference []BackendKind
	if selection.Mode == ModeInteractive {
		preference = []BackendKind{BackendHerdr, BackendTmux}
	} else {
		preference = []BackendKind{BackendTmux, BackendHerdr}
	}
	var unavailable []error
	for _, kind := range preference {
		backend, exists := r.backends[kind]
		if !exists || !supportsMode(backend, selection.Mode) {
			continue
		}
		if err := backend.Ready(ctx); err != nil {
			unavailable = append(unavailable, fmt.Errorf("%s: %w", kind, err))
			continue
		}
		return backend, nil
	}
	if len(unavailable) > 0 {
		return nil, fmt.Errorf("no available backend for %s mode (%v)", selection.Mode, errors.Join(unavailable...))
	}
	return nil, fmt.Errorf("no registered backend supports %s mode", selection.Mode)
}

func supportsMode(backend Backend, mode Mode) bool {
	for _, capability := range backend.Capabilities() {
		if (mode == ModeInteractive && capability == CapabilityInteractive) ||
			(mode == ModeHeadless && capability == CapabilityHeadless) {
			return true
		}
	}
	return false
}

func isKnownBackend(kind BackendKind) bool {
	switch kind {
	case BackendHerdr, BackendTmux, BackendZellij:
		return true
	default:
		return false
	}
}
