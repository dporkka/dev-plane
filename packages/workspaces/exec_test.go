package workspaces

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type recordedCommand struct {
	dir  string
	name string
	args []string
}

type fakeCommandRunner struct {
	outputs map[string][]byte
	errs    map[string]error
	calls   []recordedCommand
}

func (f *fakeCommandRunner) Run(_ context.Context, dir, name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, recordedCommand{dir: dir, name: name, args: append([]string(nil), args...)})
	if err := f.errs[key]; err != nil {
		return nil, err
	}
	return f.outputs[key], nil
}

func TestHerdrBackendListProjectsWorkspaceMetadata(t *testing.T) {
	runner := &fakeCommandRunner{outputs: map[string][]byte{
		"herdr status server --json": []byte(`{"running":true}`),
		"herdr workspace list":       []byte(`{"id":"cli:workspace:list","result":{"type":"workspace_list","workspaces":[{"workspace_id":"w6","label":"Adacavo","focused":true},{"workspace_id":"wB","label":"SignValue-Website","focused":false}]}}`),
	}}
	backend := NewHerdrBackend("herdr", runner)
	if err := backend.Ready(context.Background()); err != nil {
		t.Fatalf("Ready() error = %v", err)
	}
	workspaces, err := backend.List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(workspaces) != 2 {
		t.Fatalf("len(workspaces) = %d, want 2", len(workspaces))
	}
	if workspaces[0].ID != "w6" || workspaces[0].Label != "Adacavo" || workspaces[0].Status != WorkspaceActive {
		t.Fatalf("first workspace = %#v", workspaces[0])
	}
	if workspaces[1].ID != "wB" || workspaces[1].Status != WorkspaceActive {
		t.Fatalf("second workspace = %#v", workspaces[1])
	}
}

func TestHerdrBackendCreateFocusCloseUseExactWorkspaceID(t *testing.T) {
	runner := &fakeCommandRunner{outputs: map[string][]byte{
		"herdr workspace create --cwd /work/repo --label Review --focus": []byte(`{"result":{"workspace_id":"w42"}}`),
	}}
	backend := NewHerdrBackend("herdr", runner)
	created, err := backend.Create(context.Background(), CreateRequest{
		Key: "review-42", Label: "Review", WorkingDirectory: "/work/repo", Mode: ModeInteractive,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.ID != "w42" || created.Backend != BackendHerdr {
		t.Fatalf("created = %#v", created)
	}
	if err := backend.Focus(context.Background(), created.ID); err != nil {
		t.Fatalf("Focus() error = %v", err)
	}
	if err := backend.Close(context.Background(), created.ID); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if got, want := runner.calls[1].args, []string{"workspace", "focus", "w42"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("focus args = %#v, want %#v", got, want)
	}
	if got, want := runner.calls[2].args, []string{"workspace", "close", "w42"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("close args = %#v, want %#v", got, want)
	}
}

func TestHerdrBackendFailsClosedWhenServerUnavailable(t *testing.T) {
	runner := &fakeCommandRunner{outputs: map[string][]byte{"herdr status server --json": []byte(`{"running":false}`)}}
	backend := NewHerdrBackend("herdr", runner)
	if err := backend.Ready(context.Background()); err == nil {
		t.Fatal("Ready() unexpectedly succeeded")
	}
	if _, err := backend.Create(context.Background(), CreateRequest{Key: "x", Label: "X", WorkingDirectory: "/tmp", Mode: ModeInteractive}); err == nil {
		t.Fatal("Create() unexpectedly succeeded")
	}
}

func TestTmuxBackendCreateListFocusCloseAndAttach(t *testing.T) {
	runner := &fakeCommandRunner{outputs: map[string][]byte{
		"tmux list-sessions -F #{session_name}\t#{session_path}": []byte("repo-task\t/work/repo \n"),
	}}
	backend := NewTmuxBackend("tmux", runner)
	if err := backend.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	workspaces, err := backend.List(context.Background())
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(workspaces) != 1 || workspaces[0].ID != "repo-task" || workspaces[0].WorkingDirectory != "/work/repo " {
		t.Fatalf("workspaces = %#v", workspaces)
	}
	created, err := backend.Create(context.Background(), CreateRequest{Key: "repo-task", Label: "Repo Task", WorkingDirectory: "/work/repo", Mode: ModeHeadless})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.Status != WorkspaceReady {
		t.Fatalf("created status = %q", created.Status)
	}
	if err := backend.Focus(context.Background(), "repo-task"); err != nil {
		t.Fatalf("Focus() error = %v", err)
	}
	attach, err := backend.AttachCommand("repo-task")
	if err != nil {
		t.Fatalf("AttachCommand() error = %v", err)
	}
	if want := []string{"tmux", "attach-session", "-t", "=repo-task"}; !reflect.DeepEqual(attach, want) {
		t.Fatalf("attach = %#v, want %#v", attach, want)
	}
	if err := backend.Close(context.Background(), "repo-task"); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestTmuxAndZellijTreatMissingServerAsEmptySessionList(t *testing.T) {
	tmuxRunner := &fakeCommandRunner{errs: map[string]error{
		"tmux list-sessions -F #{session_name}\t#{session_path}": errors.New("tmux list-sessions: exit status 1: error connecting to /tmp/tmux-1000/default (No such file or directory)"),
	}}
	workspaces, err := NewTmuxBackend("tmux", tmuxRunner).List(context.Background())
	if err != nil || len(workspaces) != 0 {
		t.Fatalf("tmux empty list = %#v, %v", workspaces, err)
	}

	zellijRunner := &fakeCommandRunner{errs: map[string]error{
		"zellij list-sessions --no-formatting": errors.New("zellij list-sessions: exit status 1: no active zellij sessions found"),
	}}
	workspaces, err = NewZellijBackend("zellij", zellijRunner).List(context.Background())
	if err != nil || len(workspaces) != 0 {
		t.Fatalf("Zellij empty list = %#v, %v", workspaces, err)
	}
}

func TestZellijBackendCreatesDetachedAndReturnsLocalAttachCommand(t *testing.T) {
	runner := &fakeCommandRunner{outputs: map[string][]byte{
		"zellij list-sessions --no-formatting": []byte(""),
	}}
	backend := NewZellijBackend("zellij", runner)
	if err := backend.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	created, err := backend.Create(context.Background(), CreateRequest{Key: "review-ui", Label: "Review UI", WorkingDirectory: "/work/repo", Mode: ModeInteractive})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.ID != "review-ui" {
		t.Fatalf("created ID = %q", created.ID)
	}
	if got := runner.calls[1]; got.dir != "/work/repo" || !reflect.DeepEqual(got.args, []string{"attach", "--create-background", "review-ui"}) {
		t.Fatalf("create command = %#v", got)
	}
	attach, err := backend.AttachCommand("review-ui")
	if err != nil {
		t.Fatalf("AttachCommand() error = %v", err)
	}
	if want := []string{"zellij", "attach", "review-ui"}; !reflect.DeepEqual(attach, want) {
		t.Fatalf("attach = %#v, want %#v", attach, want)
	}
	if err := backend.Focus(context.Background(), "review-ui"); err != nil {
		t.Fatalf("Focus() error = %v", err)
	}
	if err := backend.Close(context.Background(), "review-ui"); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestTmuxRejectsDotKeysBeforeCreateBecauseTmuxNormalizesThem(t *testing.T) {
	runner := &fakeCommandRunner{}
	backend := NewTmuxBackend("tmux", runner)
	_, err := backend.Create(context.Background(), CreateRequest{Key: "repo.task", Label: "Repo Task", WorkingDirectory: "/work/repo", Mode: ModeHeadless})
	if err == nil || !strings.Contains(err.Error(), "must not contain dots") {
		t.Fatalf("Create error = %v", err)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("tmux was called for rejected key: %#v", runner.calls)
	}
}

func TestZellijListPreservesExitedSessionState(t *testing.T) {
	runner := &fakeCommandRunner{outputs: map[string][]byte{
		"zellij list-sessions --no-formatting": []byte("active-session [Created 2m ago]\nold-session (EXITED - 2h ago)\n"),
	}}
	got, err := NewZellijBackend("zellij", runner).List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("sessions = %#v", got)
	}
	if got[0].ID != "active-session" || got[0].Status != WorkspaceActive {
		t.Fatalf("active = %#v", got[0])
	}
	if got[1].ID != "old-session" || got[1].Status != WorkspaceClosed {
		t.Fatalf("exited = %#v", got[1])
	}
}

func TestZellijFocusPlacesSessionBeforeAction(t *testing.T) {
	runner := &fakeCommandRunner{}
	if err := NewZellijBackend("zellij", runner).Focus(context.Background(), "review-ui"); err != nil {
		t.Fatal(err)
	}
	if got, want := runner.calls[0].args, []string{"--session", "review-ui", "action", "go-to-tab", "1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
}

func TestBackendNamesAndIDsRejectUnsafeValues(t *testing.T) {
	backend := NewTmuxBackend("tmux", &fakeCommandRunner{})
	for _, id := range []string{"", "../escape", "x;touch /tmp/pwned", "name with spaces"} {
		if _, err := backend.AttachCommand(id); err == nil {
			t.Errorf("AttachCommand(%q) unexpectedly succeeded", id)
		}
	}
	if err := backend.Close(context.Background(), "../escape"); err == nil {
		t.Fatal("Close accepted an unsafe ID")
	}
}

func TestNewLocalRegistryRegistersAllSupportedAdapters(t *testing.T) {
	runner := &fakeCommandRunner{outputs: map[string][]byte{
		"herdr status server --json": []byte(`{"running":false}`),
		"tmux -V":                    []byte("tmux 3.5a"),
		"zellij --version":           []byte("zellij 0.44.3"),
	}}
	registry, err := NewLocalRegistryWithRunner(runner)
	if err != nil {
		t.Fatalf("NewLocalRegistryWithRunner() error = %v", err)
	}
	selected, err := registry.Select(context.Background(), Selection{Backend: BackendAuto, Mode: ModeInteractive})
	if err != nil {
		t.Fatalf("Select() error = %v", err)
	}
	if selected.Kind() != BackendTmux {
		t.Fatalf("selected = %q, want tmux after unavailable Herdr", selected.Kind())
	}
	selected, err = registry.Select(context.Background(), Selection{Backend: BackendZellij, Mode: ModeInteractive})
	if err != nil {
		t.Fatalf("explicit Zellij Select() error = %v", err)
	}
	if selected.Kind() != BackendZellij {
		t.Fatalf("explicit selection = %q, want zellij", selected.Kind())
	}
}

func TestExecBackendErrorsRetainCommandContext(t *testing.T) {
	runner := &fakeCommandRunner{errs: map[string]error{"tmux list-sessions -F #{session_name}\t#{session_path}": errors.New("permission denied")}}
	backend := NewTmuxBackend("tmux", runner)
	_, err := backend.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "tmux") || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("List error = %v", err)
	}
}
