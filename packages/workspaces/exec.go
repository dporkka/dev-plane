package workspaces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// CommandRunner executes a binary directly with argv (never through a shell).
// Implementations are injectable so backend behavior can be tested without
// creating real user sessions.
type CommandRunner interface {
	Run(ctx context.Context, dir, name string, args ...string) ([]byte, error)
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(output))
		if detail != "" {
			return output, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, detail)
		}
		return output, fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return output, nil
}

type commandBackend struct {
	kind   BackendKind
	binary string
	runner CommandRunner
}

func newCommandBackend(kind BackendKind, binary string, runner CommandRunner) commandBackend {
	if strings.TrimSpace(binary) == "" {
		switch kind {
		case BackendHerdr:
			binary = "herdr"
		case BackendTmux:
			binary = "tmux"
		case BackendZellij:
			binary = "zellij"
		}
	}
	if runner == nil {
		runner = ExecCommandRunner{}
	}
	return commandBackend{kind: kind, binary: binary, runner: runner}
}

func (b commandBackend) Kind() BackendKind { return b.kind }

func (b commandBackend) run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	output, err := b.runner.Run(ctx, dir, b.binary, args...)
	if err != nil {
		return output, fmt.Errorf("%s backend: %w", b.kind, err)
	}
	return output, nil
}

func (b commandBackend) AttachCommand(id string) ([]string, error) {
	if err := validateWorkspaceID(id); err != nil {
		return nil, err
	}
	switch b.kind {
	case BackendHerdr:
		return []string{b.binary}, nil
	case BackendTmux:
		return []string{b.binary, "attach-session", "-t", "=" + id}, nil
	case BackendZellij:
		return []string{b.binary, "attach", id}, nil
	default:
		return nil, fmt.Errorf("backend %q has no local attach command", b.kind)
	}
}

type HerdrBackend struct{ commandBackend }
type TmuxBackend struct{ commandBackend }
type ZellijBackend struct{ commandBackend }

func NewHerdrBackend(binary string, runner CommandRunner) *HerdrBackend {
	return &HerdrBackend{commandBackend: newCommandBackend(BackendHerdr, binary, runner)}
}
func NewTmuxBackend(binary string, runner CommandRunner) *TmuxBackend {
	return &TmuxBackend{commandBackend: newCommandBackend(BackendTmux, binary, runner)}
}
func NewZellijBackend(binary string, runner CommandRunner) *ZellijBackend {
	return &ZellijBackend{commandBackend: newCommandBackend(BackendZellij, binary, runner)}
}

func (b *HerdrBackend) Capabilities() []Capability {
	return []Capability{CapabilityInteractive, CapabilityPersistent, CapabilityRemoteAttach}
}
func (b *TmuxBackend) Capabilities() []Capability {
	return []Capability{CapabilityInteractive, CapabilityHeadless, CapabilityPersistent, CapabilityRemoteAttach}
}
func (b *ZellijBackend) Capabilities() []Capability {
	return []Capability{CapabilityInteractive, CapabilityPersistent, CapabilityRemoteAttach}
}

func (b *HerdrBackend) Ready(ctx context.Context) error {
	output, err := b.run(ctx, "", "status", "server", "--json")
	if err != nil {
		return err
	}
	var status struct {
		Running bool `json:"running"`
	}
	if err := json.Unmarshal(output, &status); err != nil {
		return fmt.Errorf("decode herdr server status: %w", err)
	}
	if !status.Running {
		return errors.New("herdr server is not running")
	}
	return nil
}
func (b *TmuxBackend) Ready(ctx context.Context) error {
	_, err := b.run(ctx, "", "-V")
	return err
}
func (b *ZellijBackend) Ready(ctx context.Context) error {
	_, err := b.run(ctx, "", "--version")
	return err
}

type herdrWorkspaceList struct {
	Result struct {
		Workspaces []struct {
			ID      string `json:"workspace_id"`
			Label   string `json:"label"`
			Focused bool   `json:"focused"`
		} `json:"workspaces"`
	} `json:"result"`
}

func (b *HerdrBackend) List(ctx context.Context) ([]Workspace, error) {
	output, err := b.run(ctx, "", "workspace", "list")
	if err != nil {
		return nil, err
	}
	var response herdrWorkspaceList
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, fmt.Errorf("decode Herdr workspace list: %w", err)
	}
	now := time.Now().UTC()
	workspaces := make([]Workspace, 0, len(response.Result.Workspaces))
	for _, item := range response.Result.Workspaces {
		if err := validateWorkspaceID(item.ID); err != nil {
			return nil, fmt.Errorf("herdr returned unsafe workspace ID: %w", err)
		}
		// A listed Herdr workspace is an extant session; focus is not modeled as
		// liveness and must not make unfocused workspaces appear inactive.
		status := WorkspaceActive
		workspaces = append(workspaces, Workspace{
			ID: item.ID, Backend: BackendHerdr, Key: item.ID, Label: item.Label,
			Status: status, UpdatedAt: now,
		})
	}
	return workspaces, nil
}

func (b *HerdrBackend) Create(ctx context.Context, request CreateRequest) (Workspace, error) {
	if err := request.Validate(); err != nil {
		return Workspace{}, err
	}
	if request.Mode != ModeInteractive {
		return Workspace{}, errors.New("herdr backend does not advertise headless workspace capability")
	}
	args := []string{"workspace", "create", "--cwd", request.WorkingDirectory, "--label", request.Label, "--focus"}
	output, err := b.run(ctx, "", args...)
	if err != nil {
		return Workspace{}, err
	}
	var response struct {
		Result struct {
			ID string `json:"workspace_id"`
		} `json:"result"`
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return Workspace{}, fmt.Errorf("decode herdr create response: %w", err)
	}
	if err := validateWorkspaceID(response.Result.ID); err != nil {
		return Workspace{}, fmt.Errorf("herdr returned unsafe workspace ID: %w", err)
	}
	now := time.Now().UTC()
	return Workspace{ID: response.Result.ID, Backend: BackendHerdr, Key: request.Key,
		Label: request.Label, WorkingDirectory: request.WorkingDirectory, Status: WorkspaceActive,
		CreatedAt: now, UpdatedAt: now}, nil
}
func (b *HerdrBackend) Focus(ctx context.Context, id string) error {
	if err := validateWorkspaceID(id); err != nil {
		return err
	}
	_, err := b.run(ctx, "", "workspace", "focus", id)
	return err
}
func (b *HerdrBackend) Close(ctx context.Context, id string) error {
	if err := validateWorkspaceID(id); err != nil {
		return err
	}
	_, err := b.run(ctx, "", "workspace", "close", id)
	return err
}

func (b *TmuxBackend) List(ctx context.Context) ([]Workspace, error) {
	output, err := b.run(ctx, "", "list-sessions", "-F", "#{session_name}\t#{session_path}")
	if err != nil {
		// tmux returns a nonzero status when no server socket exists yet.
		message := strings.ToLower(err.Error())
		if strings.Contains(message, "no server running") || strings.Contains(message, "no current server") ||
			(strings.Contains(message, "error connecting to") && strings.Contains(message, "no such file or directory")) {
			return []Workspace{}, nil
		}
		return nil, err
	}
	now := time.Now().UTC()
	var workspaces []Workspace
	for _, line := range strings.Split(strings.TrimRight(string(output), "\r\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("parse tmux session row %q: expected tab-separated name and path", line)
		}
		if err := validateWorkspaceID(parts[0]); err != nil {
			return nil, fmt.Errorf("tmux returned unsafe session name: %w", err)
		}
		workspaces = append(workspaces, Workspace{ID: parts[0], Backend: BackendTmux, Key: parts[0],
			Label: parts[0], WorkingDirectory: parts[1], Status: WorkspaceActive, UpdatedAt: now})
	}
	return workspaces, nil
}
func (b *TmuxBackend) Create(ctx context.Context, request CreateRequest) (Workspace, error) {
	if err := request.Validate(); err != nil {
		return Workspace{}, err
	}
	_, err := b.run(ctx, "", "new-session", "-d", "-s", request.Key, "-c", request.WorkingDirectory)
	if err != nil {
		return Workspace{}, err
	}
	now := time.Now().UTC()
	return Workspace{ID: request.Key, Backend: BackendTmux, Key: request.Key, Label: request.Label,
		WorkingDirectory: request.WorkingDirectory, Status: WorkspaceReady, CreatedAt: now, UpdatedAt: now}, nil
}
func (b *TmuxBackend) Focus(ctx context.Context, id string) error {
	if err := validateWorkspaceID(id); err != nil {
		return err
	}
	_, err := b.run(ctx, "", "switch-client", "-t", "="+id)
	if err != nil {
		return fmt.Errorf("focus tmux session (requires an attached tmux client): %w", err)
	}
	return nil
}
func (b *TmuxBackend) Close(ctx context.Context, id string) error {
	if err := validateWorkspaceID(id); err != nil {
		return err
	}
	_, err := b.run(ctx, "", "kill-session", "-t", "="+id)
	return err
}

func (b *ZellijBackend) List(ctx context.Context) ([]Workspace, error) {
	output, err := b.run(ctx, "", "list-sessions", "--no-formatting")
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no active zellij sessions found") {
			return []Workspace{}, nil
		}
		return nil, err
	}
	now := time.Now().UTC()
	var workspaces []Workspace
	for _, line := range strings.Split(strings.TrimRight(string(output), "\r\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.Contains(strings.ToLower(line), "no active zellij sessions") {
			continue
		}
		// Zellij appends state metadata after the session name. The active
		// marker is bracketed; exited-session output uses a parenthesized marker.
		id := line
		if index := strings.Index(id, "["); index >= 0 {
			id = id[:index]
		}
		if index := strings.Index(strings.ToUpper(id), " (EXITED"); index >= 0 {
			id = id[:index]
		}
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if err := validateWorkspaceID(id); err != nil {
			return nil, fmt.Errorf("zellij returned unsafe session name: %w", err)
		}
		status := WorkspaceActive
		if strings.Contains(strings.ToUpper(line), "EXITED") {
			status = WorkspaceClosed
		}
		workspaces = append(workspaces, Workspace{ID: id, Backend: BackendZellij, Key: id,
			Label: id, Status: status, UpdatedAt: now})
	}
	return workspaces, nil
}
func (b *ZellijBackend) Create(ctx context.Context, request CreateRequest) (Workspace, error) {
	if err := request.Validate(); err != nil {
		return Workspace{}, err
	}
	_, err := b.run(ctx, request.WorkingDirectory, "attach", "--create-background", request.Key)
	if err != nil {
		return Workspace{}, err
	}
	now := time.Now().UTC()
	return Workspace{ID: request.Key, Backend: BackendZellij, Key: request.Key, Label: request.Label,
		WorkingDirectory: request.WorkingDirectory, Status: WorkspaceReady, CreatedAt: now, UpdatedAt: now}, nil
}
func (b *ZellijBackend) Focus(ctx context.Context, id string) error {
	if err := validateWorkspaceID(id); err != nil {
		return err
	}
	// A daemon cannot switch the foreground terminal on another client. Focus the
	// session's first tab; a local client receives AttachCommand to attach to it.
	_, err := b.run(ctx, "", "--session", id, "action", "go-to-tab", "1")
	return err
}
func (b *ZellijBackend) Close(ctx context.Context, id string) error {
	if err := validateWorkspaceID(id); err != nil {
		return err
	}
	_, err := b.run(ctx, "", "kill-session", id)
	return err
}

// NewLocalRegistry builds the default local command adapters. It does not
// start daemons or sessions; callers select a backend and invoke operations.
func NewLocalRegistry() (*Registry, error) {
	return NewLocalRegistryWithRunner(nil)
}

// NewLocalRegistryWithRunner is useful for embedding and deterministic tests.
func NewLocalRegistryWithRunner(runner CommandRunner) (*Registry, error) {
	return NewRegistry(
		NewHerdrBackend("", runner),
		NewTmuxBackend("", runner),
		NewZellijBackend("", runner),
	)
}

func validateWorkspaceID(id string) error {
	if !workspaceKeyPattern.MatchString(id) {
		return fmt.Errorf("workspace ID must match [A-Za-z0-9][A-Za-z0-9._-]{0,62}")
	}
	return nil
}
