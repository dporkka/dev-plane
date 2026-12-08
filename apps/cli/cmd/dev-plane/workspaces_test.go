package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/events"
	"github.com/ai-dev-control-plane/workspaces"
)

type fakeWorkspaceBackend struct {
	kind      workspaces.BackendKind
	caps      []workspaces.Capability
	items     []workspaces.Workspace
	created   workspaces.CreateRequest
	focused   string
	closed    string
	readyErr  error
	createErr error
}

func (f *fakeWorkspaceBackend) Kind() workspaces.BackendKind          { return f.kind }
func (f *fakeWorkspaceBackend) Capabilities() []workspaces.Capability { return f.caps }
func (f *fakeWorkspaceBackend) Ready(context.Context) error           { return f.readyErr }
func (f *fakeWorkspaceBackend) List(context.Context) ([]workspaces.Workspace, error) {
	return f.items, nil
}
func (f *fakeWorkspaceBackend) Create(_ context.Context, r workspaces.CreateRequest) (workspaces.Workspace, error) {
	f.created = r
	if f.createErr != nil {
		return workspaces.Workspace{}, f.createErr
	}
	now := time.Now().UTC()
	return workspaces.Workspace{ID: "ws-1", Backend: f.kind, Key: r.Key, Label: r.Label, WorkingDirectory: r.WorkingDirectory, Status: workspaces.WorkspaceReady, CreatedAt: now, UpdatedAt: now}, nil
}
func (f *fakeWorkspaceBackend) Focus(_ context.Context, id string) error { f.focused = id; return nil }
func (f *fakeWorkspaceBackend) Close(_ context.Context, id string) error { f.closed = id; return nil }
func (f *fakeWorkspaceBackend) AttachCommand(id string) ([]string, error) {
	return []string{"fake-attach", string(f.kind), id}, nil
}

type failedWriter struct{}

func (failedWriter) Write([]byte) (int, error) { return 0, errors.New("output device unavailable") }

func newFakeWorkspaceRegistry(t *testing.T, backends ...workspaces.Backend) *workspaces.Registry {
	t.Helper()
	registry, err := workspaces.NewRegistry(backends...)
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

func TestWorkspacesListJSONUsesSelectedBackend(t *testing.T) {
	backend := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityHeadless}, items: []workspaces.Workspace{{ID: "w1", Backend: workspaces.BackendTmux, Label: "build", Status: workspaces.WorkspaceReady}}}
	registry := newFakeWorkspaceRegistry(t, backend)
	var out strings.Builder
	err := runWorkspacesWithRegistry([]string{"list", "--backend", "tmux", "--mode", "headless", "--json"}, registry, &out, nil)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var got []workspaces.Workspace
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	if len(got) != 1 || got[0].ID != "w1" {
		t.Fatalf("list result: %#v", got)
	}
}

func TestWorkspacesCreateValidatesDirectoryAndReturnsCreatedWorkspace(t *testing.T) {
	dir := t.TempDir()
	backend := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityHeadless}}
	registry := newFakeWorkspaceRegistry(t, backend)
	var out strings.Builder
	err := runWorkspacesWithRegistry([]string{"create", "--key", "build-1", "--cwd", dir, "--backend", "tmux", "--mode", "headless", "--json"}, registry, &out, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if backend.created.Key != "build-1" || backend.created.Label != "build-1" || backend.created.WorkingDirectory != dir {
		t.Fatalf("request: %#v", backend.created)
	}
	var got workspaces.Workspace
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	if got.ID != "ws-1" {
		t.Fatalf("created workspace: %#v", got)
	}
}

func TestWorkspacesCreateRejectsMissingDirectoryBeforeBackend(t *testing.T) {
	backend := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityHeadless}}
	registry := newFakeWorkspaceRegistry(t, backend)
	err := runWorkspacesWithRegistry([]string{"create", "--key", "build-1", "--cwd", filepath.Join(t.TempDir(), "missing"), "--backend", "tmux", "--mode", "headless"}, registry, &strings.Builder{}, nil)
	if err == nil || backend.created.Key != "" {
		t.Fatalf("missing directory must fail before backend create: err=%v request=%#v", err, backend.created)
	}
}

func TestWorkspacesAttachUsesLocalCommandAndHerdrFocus(t *testing.T) {
	herdr := &fakeWorkspaceBackend{kind: workspaces.BackendHerdr, caps: []workspaces.Capability{workspaces.CapabilityInteractive}}
	registry := newFakeWorkspaceRegistry(t, herdr)
	var attached []string
	err := runWorkspacesWithRegistry([]string{"attach", "w42", "--backend", "herdr"}, registry, &strings.Builder{}, func(argv []string) error { attached = argv; return nil })
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if herdr.focused != "w42" {
		t.Fatalf("focused ID = %q", herdr.focused)
	}
	if !reflect.DeepEqual(attached, []string{"fake-attach", "herdr", "w42"}) {
		t.Fatalf("attach argv = %#v", attached)
	}
}

func TestWorkspacesAttachTmuxDoesNotRequireExistingClient(t *testing.T) {
	tmux := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityInteractive, workspaces.CapabilityHeadless}}
	registry := newFakeWorkspaceRegistry(t, tmux)
	var attached []string
	err := runWorkspacesWithRegistry([]string{"attach", "build-1", "--backend", "tmux"}, registry, &strings.Builder{}, func(argv []string) error { attached = argv; return nil })
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if tmux.focused != "" {
		t.Fatalf("tmux must not switch-client before attach, focused=%q", tmux.focused)
	}
	if !reflect.DeepEqual(attached, []string{"fake-attach", "tmux", "build-1"}) {
		t.Fatalf("attach argv = %#v", attached)
	}
}

func TestWorkspacesCloseRequiresExplicitBackend(t *testing.T) {
	tmux := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityHeadless}}
	registry := newFakeWorkspaceRegistry(t, tmux)
	var out strings.Builder
	if err := runWorkspacesWithRegistry([]string{"close", "w1", "--backend", "auto"}, registry, &out, nil); err == nil {
		t.Fatal("auto close unexpectedly accepted")
	}
	if tmux.closed != "" {
		t.Fatalf("workspace was closed despite invalid backend: %q", tmux.closed)
	}
	if err := runWorkspacesWithRegistry([]string{"close", "w1", "--backend", "tmux"}, registry, &out, nil); err != nil {
		t.Fatalf("explicit close: %v", err)
	}
	if tmux.closed != "w1" {
		t.Fatalf("closed ID = %q", tmux.closed)
	}
	if !strings.Contains(out.String(), "Closed tmux workspace w1") {
		t.Fatalf("close output = %q", out.String())
	}
}

func TestWorkspacesExplicitBackendFailsClosed(t *testing.T) {
	herdr := &fakeWorkspaceBackend{kind: workspaces.BackendHerdr, caps: []workspaces.Capability{workspaces.CapabilityInteractive}, readyErr: errors.New("server stopped")}
	tmux := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityInteractive, workspaces.CapabilityHeadless}}
	registry := newFakeWorkspaceRegistry(t, herdr, tmux)
	err := runWorkspacesWithRegistry([]string{"list", "--backend", "herdr"}, registry, &strings.Builder{}, nil)
	if err == nil || !strings.Contains(err.Error(), "server stopped") {
		t.Fatalf("explicit backend should fail closed, got %v", err)
	}
}

func TestWorkspacesRejectUnknownActionsAndModes(t *testing.T) {
	registry := newFakeWorkspaceRegistry(t, &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityHeadless}})
	for _, args := range [][]string{{"unknown"}, {"list", "--mode", "maybe"}, {"attach", "w1", "--backend", "auto"}} {
		if err := runWorkspacesWithRegistry(args, registry, &strings.Builder{}, nil); err == nil {
			t.Errorf("args %#v unexpectedly succeeded", args)
		}
	}
}

func TestLocalAttachRequiresExecutable(t *testing.T) {
	old := execLocalAttach
	_ = old
	// Ensure local process execution fails cleanly for an absent executable.
	if err := execLocalAttach([]string{filepath.Join(os.TempDir(), "does-not-exist-factory-attach")}); err == nil {
		t.Fatal("missing executable unexpectedly succeeded")
	}
}

func TestWorkspacesCreatePublishesTenantScopedLifecycleEventWhenRequested(t *testing.T) {
	dir := t.TempDir()
	backend := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityHeadless}}
	registry := newFakeWorkspaceRegistry(t, backend)
	var published []events.WorkspaceEvent
	var out strings.Builder
	err := runWorkspacesWithHooks([]string{"create", "--key", "build-2", "--cwd", dir, "--backend", "tmux", "--mode", "headless", "--publish-events", "--organization-id", "org-42", "--actor-id", "user-7"}, registry, &out, nil, func(event events.WorkspaceEvent) error {
		published = append(published, event)
		return event.Validate()
	})
	if err != nil {
		t.Fatalf("create with event: %v", err)
	}
	if len(published) != 1 {
		t.Fatalf("published events = %d, want 1", len(published))
	}
	event := published[0]
	if event.OrganizationID != "org-42" || event.ActorID != "user-7" || event.WorkspaceID != "ws-1" || event.Action != "created" || event.Backend != "tmux" {
		t.Fatalf("published event = %#v", event)
	}
	if event.WorkingDirectory != "" {
		t.Fatalf("local absolute path must not be published: %q", event.WorkingDirectory)
	}
}

func TestWorkspacesClosePublishesTenantScopedLifecycleEventWhenRequested(t *testing.T) {
	tmux := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityHeadless}}
	registry := newFakeWorkspaceRegistry(t, tmux)
	var published []events.WorkspaceEvent
	err := runWorkspacesWithHooks([]string{"close", "build-1", "--backend", "tmux", "--publish-events", "--organization-id", "org-42"}, registry, &strings.Builder{}, nil, func(event events.WorkspaceEvent) error {
		published = append(published, event)
		return event.Validate()
	})
	if err != nil {
		t.Fatalf("close with event: %v", err)
	}
	if tmux.closed != "build-1" {
		t.Fatalf("closed ID = %q", tmux.closed)
	}
	if len(published) != 1 || published[0].Action != "closed" || published[0].OrganizationID != "org-42" {
		t.Fatalf("published events = %#v", published)
	}
	if published[0].Label != "" {
		t.Fatalf("closed event must not use workspace ID as display label: %#v", published[0])
	}
}

func TestWorkspacesEventPublishingRequiresTenantAndNeverRollsBackOperation(t *testing.T) {
	dir := t.TempDir()
	tmux := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityHeadless}}
	registry := newFakeWorkspaceRegistry(t, tmux)
	err := runWorkspacesWithHooks([]string{"create", "--key", "build-3", "--cwd", dir, "--backend", "tmux", "--mode", "headless", "--publish-events"}, registry, &strings.Builder{}, nil, func(events.WorkspaceEvent) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "organization-id") {
		t.Fatalf("missing tenant should fail, got %v", err)
	}
	if tmux.created.Key != "" {
		t.Fatal("workspace was created before tenant requirement was validated")
	}

	err = runWorkspacesWithHooks([]string{"create", "--key", "build-4", "--cwd", dir, "--backend", "tmux", "--mode", "headless", "--publish-events", "--organization-id", "org-1"}, registry, &strings.Builder{}, nil, func(events.WorkspaceEvent) error { return errors.New("NATS unavailable") })
	if err == nil || !strings.Contains(err.Error(), "was created") {
		t.Fatalf("publish failure should explain completed workspace mutation, got %v", err)
	}
	if tmux.created.Key != "build-4" {
		t.Fatalf("workspace mutation was unexpectedly rolled back: %#v", tmux.created)
	}
}

func TestWorkspaceEventTenantIsValidatedBeforeCreateOrClose(t *testing.T) {
	dir := t.TempDir()
	tmux := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityHeadless}}
	registry := newFakeWorkspaceRegistry(t, tmux)
	publish := func(events.WorkspaceEvent) error { return nil }
	err := runWorkspacesWithHooks([]string{"create", "--key", "build-5", "--cwd", dir, "--backend", "tmux", "--mode", "headless", "--publish-events", "--organization-id", "org.42"}, registry, &strings.Builder{}, nil, publish)
	if err == nil || !strings.Contains(err.Error(), "invalid --organization-id") {
		t.Fatalf("invalid create tenant error = %v", err)
	}
	if tmux.created.Key != "" {
		t.Fatal("workspace created before NATS subject validation")
	}
	err = runWorkspacesWithHooks([]string{"close", "build-5", "--backend", "tmux", "--publish-events", "--organization-id", "org.42"}, registry, &strings.Builder{}, nil, publish)
	if err == nil || !strings.Contains(err.Error(), "invalid --organization-id") {
		t.Fatalf("invalid close tenant error = %v", err)
	}
	if tmux.closed != "" {
		t.Fatal("workspace closed before NATS subject validation")
	}
}

func TestWorkspacesCreateAndCloseReportOutputFailureAfterMutation(t *testing.T) {
	dir := t.TempDir()
	tmux := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityHeadless}}
	registry := newFakeWorkspaceRegistry(t, tmux)
	err := runWorkspacesWithRegistry([]string{"create", "--key", "build-output", "--cwd", dir, "--backend", "tmux", "--mode", "headless"}, registry, failedWriter{}, nil)
	if err == nil || !strings.Contains(err.Error(), "was created") {
		t.Fatalf("create output error = %v", err)
	}
	if tmux.created.Key != "build-output" {
		t.Fatal("expected create mutation to have completed")
	}
	err = runWorkspacesWithRegistry([]string{"close", "build-output", "--backend", "tmux"}, registry, failedWriter{}, nil)
	if err == nil || !strings.Contains(err.Error(), "was closed") {
		t.Fatalf("close output error = %v", err)
	}
	if tmux.closed != "build-output" {
		t.Fatal("expected close mutation to have completed")
	}
}

func TestWorkspaceListReportsWriterErrors(t *testing.T) {
	tmux := &fakeWorkspaceBackend{kind: workspaces.BackendTmux, caps: []workspaces.Capability{workspaces.CapabilityHeadless}}
	registry := newFakeWorkspaceRegistry(t, tmux)
	if err := runWorkspacesWithRegistry([]string{"list", "--backend", "tmux", "--mode", "headless"}, registry, failedWriter{}, nil); err == nil {
		t.Fatal("list output error was ignored")
	}
}

func TestWorkspaceEventPublicationFlagDetection(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"create", "--publish-events", "--key=x"}, true},
		{[]string{"close", "--publish-events=true"}, true},
		{[]string{"list", "--json"}, false},
	} {
		if got := requestsWorkspaceEventPublication(tc.args); got != tc.want {
			t.Errorf("requestsWorkspaceEventPublication(%#v)=%v want %v", tc.args, got, tc.want)
		}
	}
}
