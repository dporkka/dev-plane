package workspaces

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeBackend struct {
	kind     BackendKind
	caps     []Capability
	readyErr error
}

func (f fakeBackend) Kind() BackendKind                         { return f.kind }
func (f fakeBackend) Capabilities() []Capability                { return f.caps }
func (f fakeBackend) Ready(context.Context) error               { return f.readyErr }
func (f fakeBackend) List(context.Context) ([]Workspace, error) { return nil, nil }
func (f fakeBackend) Create(context.Context, CreateRequest) (Workspace, error) {
	return Workspace{}, nil
}
func (f fakeBackend) Focus(context.Context, string) error    { return nil }
func (f fakeBackend) Close(context.Context, string) error    { return nil }
func (f fakeBackend) AttachCommand(string) ([]string, error) { return nil, nil }

func TestAgentEventValidationAndTransition(t *testing.T) {
	event := AgentEvent{
		Protocol:      ProtocolAgentEventV1,
		EventID:       "evt-01",
		WorkspaceID:   "ws-01",
		AgentID:       "agent-01",
		Sequence:      2,
		PreviousState: AgentStateWorking,
		State:         AgentStateNeedsApproval,
		OccurredAt:    time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
	}
	if err := event.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if !CanTransition(AgentStateWorking, AgentStateNeedsApproval) {
		t.Fatal("working -> needs_approval must be allowed")
	}
	if CanTransition(AgentStateCompleted, AgentStateWorking) {
		t.Fatal("completed must be terminal")
	}
}

func TestAgentEventRejectsInvalidAndIncompletePayload(t *testing.T) {
	base := AgentEvent{Protocol: ProtocolAgentEventV1, EventID: "evt-1", WorkspaceID: "ws-1", AgentID: "agent-1", Sequence: 1, State: AgentStateStarting, OccurredAt: time.Now().UTC()}
	if err := base.Validate(); err != nil {
		t.Fatalf("baseline event must be valid: %v", err)
	}
	tests := []struct {
		name   string
		mutate func(*AgentEvent)
	}{
		{"unknown protocol", func(e *AgentEvent) { e.Protocol = "factory.agent.v9" }},
		{"missing identity", func(e *AgentEvent) { e.WorkspaceID = "" }},
		{"zero sequence", func(e *AgentEvent) { e.Sequence = 0 }},
		{"unknown state", func(e *AgentEvent) { e.State = "surprised" }},
		{"zero timestamp", func(e *AgentEvent) { e.OccurredAt = time.Time{} }},
		{"invalid transition", func(e *AgentEvent) { e.PreviousState = AgentStateCompleted; e.State = AgentStateWorking }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := base
			tt.mutate(&event)
			if err := event.Validate(); err == nil {
				t.Fatal("Validate() unexpectedly succeeded")
			}
		})
	}
}

func TestRegistryPrefersHerdrForInteractiveAndTmuxForHeadless(t *testing.T) {
	herdr := fakeBackend{kind: BackendHerdr, caps: []Capability{CapabilityInteractive, CapabilityPersistent}}
	tmux := fakeBackend{kind: BackendTmux, caps: []Capability{CapabilityInteractive, CapabilityHeadless, CapabilityPersistent}}
	zellij := fakeBackend{kind: BackendZellij, caps: []Capability{CapabilityInteractive, CapabilityPersistent}}
	registry, err := NewRegistry(herdr, tmux, zellij)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	got, err := registry.Select(context.Background(), Selection{Backend: BackendAuto, Mode: ModeInteractive})
	if err != nil {
		t.Fatalf("Select(interactive) error = %v", err)
	}
	if got.Kind() != BackendHerdr {
		t.Fatalf("interactive backend = %q, want herdr", got.Kind())
	}
	got, err = registry.Select(context.Background(), Selection{Backend: BackendAuto, Mode: ModeHeadless})
	if err != nil {
		t.Fatalf("Select(headless) error = %v", err)
	}
	if got.Kind() != BackendTmux {
		t.Fatalf("headless backend = %q, want tmux", got.Kind())
	}
}

func TestRegistryKeepsZellijExplicitOnly(t *testing.T) {
	herdr := fakeBackend{kind: BackendHerdr, caps: []Capability{CapabilityInteractive}, readyErr: errors.New("server unavailable")}
	tmux := fakeBackend{kind: BackendTmux, caps: []Capability{CapabilityInteractive, CapabilityHeadless}}
	zellij := fakeBackend{kind: BackendZellij, caps: []Capability{CapabilityInteractive}}
	registry, err := NewRegistry(herdr, tmux, zellij)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := registry.Select(context.Background(), Selection{Backend: BackendAuto, Mode: ModeInteractive})
	if err != nil {
		t.Fatalf("auto interactive selection: %v", err)
	}
	if selected.Kind() != BackendTmux {
		t.Fatalf("auto selected %q, want tmux fallback", selected.Kind())
	}
	selected, err = registry.Select(context.Background(), Selection{Backend: BackendZellij, Mode: ModeInteractive})
	if err != nil {
		t.Fatalf("explicit Zellij selection: %v", err)
	}
	if selected.Kind() != BackendZellij {
		t.Fatalf("explicit selection = %q, want zellij", selected.Kind())
	}
}

func TestRegistryExplicitBackendFailsClosed(t *testing.T) {
	herdr := fakeBackend{kind: BackendHerdr, caps: []Capability{CapabilityInteractive}, readyErr: errors.New("server unavailable")}
	tmux := fakeBackend{kind: BackendTmux, caps: []Capability{CapabilityInteractive, CapabilityHeadless, CapabilityPersistent}}
	registry, err := NewRegistry(herdr, tmux)
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	if _, err := registry.Select(context.Background(), Selection{Backend: BackendHerdr, Mode: ModeInteractive}); err == nil {
		t.Fatal("explicit Herdr selection unexpectedly fell back")
	}
	got, err := registry.Select(context.Background(), Selection{Backend: BackendAuto, Mode: ModeInteractive})
	if err != nil {
		t.Fatalf("automatic selection error = %v", err)
	}
	if got.Kind() != BackendTmux {
		t.Fatalf("automatic fallback = %q, want tmux", got.Kind())
	}
}

func TestRegistryRejectsDuplicatesAndUnavailableCapabilities(t *testing.T) {
	one := fakeBackend{kind: BackendHerdr, caps: []Capability{CapabilityInteractive}}
	if _, err := NewRegistry(one, one); err == nil {
		t.Fatal("duplicate backend unexpectedly accepted")
	}
	registry, err := NewRegistry(one)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Select(context.Background(), Selection{Backend: BackendAuto, Mode: ModeHeadless}); err == nil {
		t.Fatal("missing headless capability unexpectedly accepted")
	}
}

func TestCreateRequestValidation(t *testing.T) {
	valid := CreateRequest{Key: "repo-task-42", Label: "Review task 42", WorkingDirectory: "/work/task-42", Mode: ModeInteractive, Backend: BackendAuto}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*CreateRequest)
	}{
		{"unsafe key", func(r *CreateRequest) { r.Key = "../escape" }},
		{"empty label", func(r *CreateRequest) { r.Label = "" }},
		{"relative working directory", func(r *CreateRequest) { r.WorkingDirectory = "work/task" }},
		{"unknown mode", func(r *CreateRequest) { r.Mode = "background-ish" }},
		{"unknown backend", func(r *CreateRequest) { r.Backend = "rex" }},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			request := valid
			tt.mutate(&request)
			if err := request.Validate(); err == nil {
				t.Fatal("Validate() unexpectedly succeeded")
			}
		})
	}
}

func TestAgentEventRejectsSchemaLengthOverflow(t *testing.T) {
	base := AgentEvent{Protocol: ProtocolAgentEventV1, EventID: "evt-1", WorkspaceID: "ws-1", AgentID: "agent-1", Sequence: 1, State: AgentStateStarting, OccurredAt: time.Now().UTC()}
	for _, mutate := range []func(*AgentEvent){
		func(e *AgentEvent) { e.EventID = strings.Repeat("é", 129) },
		func(e *AgentEvent) { e.WorkspaceID = strings.Repeat("w", 129) },
		func(e *AgentEvent) { e.AgentID = strings.Repeat("a", 129) },
		func(e *AgentEvent) { e.Activity = strings.Repeat("x", 129) },
	} {
		event := base
		mutate(&event)
		if err := event.Validate(); err == nil {
			t.Fatal("overlong schema field unexpectedly accepted")
		}
	}
}

func TestAgentEventValidateAfterEnforcesSequenceAndPriorState(t *testing.T) {
	event := AgentEvent{Protocol: ProtocolAgentEventV1, EventID: "evt-2", WorkspaceID: "ws-1", AgentID: "agent-1", Sequence: 2, PreviousState: AgentStateWorking, State: AgentStateNeedsApproval, OccurredAt: time.Now().UTC()}
	if err := event.ValidateAfter(1, AgentStateWorking); err != nil {
		t.Fatalf("valid ordered event rejected: %v", err)
	}
	if err := event.ValidateAfter(0, AgentStateWorking); err == nil {
		t.Fatal("sequence gap unexpectedly accepted")
	}
	if err := event.ValidateAfter(1, AgentStateWaiting); err == nil {
		t.Fatal("mismatched previous state unexpectedly accepted")
	}
}
