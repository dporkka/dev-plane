package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/events"
	"github.com/ai-dev-control-plane/workspaces"
)

func runWorkspaces(args []string) error {
	if requestsWorkspaceEventPublication(args) && strings.TrimSpace(os.Getenv("NATS_URL")) == "" {
		return errors.New("nats URL is required with --publish-events")
	}
	return runWorkspacesWithHooks(args, nil, os.Stdout, execLocalAttach, publishNATSWorkspaceEvent)
}

func requestsWorkspaceEventPublication(args []string) bool {
	for _, arg := range args {
		if arg == "--publish-events" || strings.HasPrefix(arg, "--publish-events=") {
			return true
		}
	}
	return false
}

func validateWorkspaceEventTenant(organizationID string, action string) error {
	if strings.TrimSpace(organizationID) == "" {
		return errors.New("--organization-id is required with --publish-events")
	}
	var err error
	switch action {
	case "created":
		_, err = events.WorkspaceCreatedSubject(organizationID)
	case "closed":
		_, err = events.WorkspaceClosedSubject(organizationID)
	default:
		return fmt.Errorf("unsupported workspace event action %q", action)
	}
	if err != nil {
		return fmt.Errorf("invalid --organization-id: %w", err)
	}
	return nil
}

type localAttachFunc func(argv []string) error
type workspaceEventPublisher func(events.WorkspaceEvent) error

func publishNATSWorkspaceEvent(event events.WorkspaceEvent) error {
	url := strings.TrimSpace(os.Getenv("NATS_URL"))
	if url == "" {
		return errors.New("nats URL is required when --publish-events is selected")
	}
	bus, err := events.New(url)
	if err != nil {
		return fmt.Errorf("connect to workspace event bus: %w", err)
	}
	publishErr := bus.PublishWorkspaceEvent(event)
	closeErr := bus.Close()
	if publishErr != nil {
		return publishErr
	}
	if closeErr != nil {
		return fmt.Errorf("close workspace event bus after publish: %w", closeErr)
	}
	return nil
}

func newWorkspaceEventID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate workspace event ID: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func emitWorkspaceLifecycle(publish workspaceEventPublisher, organizationID, actorID string, workspace workspaces.Workspace, action string) error {
	if publish == nil {
		return errors.New("workspace event publishing is not configured")
	}
	eventID, err := newWorkspaceEventID()
	if err != nil {
		return err
	}
	event := events.WorkspaceEvent{
		Protocol: events.WorkspaceEventProtocol, EventID: eventID,
		OrganizationID: organizationID, ActorID: actorID,
		WorkspaceID: workspace.ID, Backend: string(workspace.Backend),
		// Do not publish local absolute paths: they can disclose host usernames,
		// directory layout, and private repository locations to tenant consumers.
		Action: action, Label: workspace.Label,
		Status: string(workspace.Status), OccurredAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	return publish(event)
}

func execLocalAttach(argv []string) error {
	if len(argv) == 0 {
		return errors.New("backend returned an empty attach command")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func runWorkspacesWithRegistry(args []string, registry *workspaces.Registry, out io.Writer, attach localAttachFunc) error {
	return runWorkspacesWithHooks(args, registry, out, attach, nil)
}

func runWorkspacesWithHooks(args []string, registry *workspaces.Registry, out io.Writer, attach localAttachFunc, publish workspaceEventPublisher) error {
	if len(args) == 0 {
		return errors.New("usage: dev-plane workspaces <list|create|attach|close>")
	}
	if registry == nil {
		var err error
		registry, err = workspaces.NewLocalRegistry()
		if err != nil {
			return fmt.Errorf("initialize local workspace backends: %w", err)
		}
	}
	if attach == nil {
		attach = execLocalAttach
	}

	action := args[0]
	switch action {
	case "list":
		flags := flag.NewFlagSet("workspaces list", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		backendName := flags.String("backend", "auto", "workspace backend")
		modeName := flags.String("mode", "interactive", "interactive or headless")
		jsonOutput := flags.Bool("json", false, "emit JSON")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 {
			return errors.New("usage: dev-plane workspaces list [--backend auto|herdr|tmux|zellij] [--mode interactive|headless] [--json]")
		}
		mode, err := parseWorkspaceMode(*modeName)
		if err != nil {
			return err
		}
		backend, err := registry.Select(context.Background(), workspaces.Selection{Backend: workspaces.BackendKind(*backendName), Mode: mode})
		if err != nil {
			return err
		}
		items, err := backend.List(context.Background())
		if err != nil {
			return fmt.Errorf("list %s workspaces: %w", backend.Kind(), err)
		}
		if *jsonOutput {
			encoder := json.NewEncoder(out)
			encoder.SetIndent("", "  ")
			return encoder.Encode(items)
		}
		if _, err := fmt.Fprintf(out, "ID\tBACKEND\tSTATUS\tLABEL\tWORKING DIRECTORY\n"); err != nil {
			return fmt.Errorf("write workspace list header: %w", err)
		}
		for _, item := range items {
			if _, err := fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\n", item.ID, item.Backend, item.Status, item.Label, item.WorkingDirectory); err != nil {
				return fmt.Errorf("write workspace %s row: %w", item.ID, err)
			}
		}
		return nil

	case "create":
		flags := flag.NewFlagSet("workspaces create", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		key := flags.String("key", "", "stable workspace key")
		label := flags.String("label", "", "display label (defaults to key)")
		cwd := flags.String("cwd", ".", "absolute project working directory")
		backendName := flags.String("backend", "auto", "workspace backend")
		modeName := flags.String("mode", "interactive", "interactive or headless")
		jsonOutput := flags.Bool("json", false, "emit JSON")
		publishEvents := flags.Bool("publish-events", false, "publish tenant-scoped lifecycle event to NATS after successful operation")
		organizationID := flags.String("organization-id", "", "tenant organization ID required with --publish-events")
		actorID := flags.String("actor-id", "", "optional actor ID for lifecycle event")
		if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 || *key == "" {
			return errors.New("usage: dev-plane workspaces create --key=<key> [--label=<label>] [--cwd=<path>] [--backend=auto|herdr|tmux|zellij] [--mode=interactive|headless] [--json]")
		}
		mode, err := parseWorkspaceMode(*modeName)
		if err != nil {
			return err
		}
		absolute, err := filepath.Abs(*cwd)
		if err != nil {
			return fmt.Errorf("resolve working directory: %w", err)
		}
		info, err := os.Stat(absolute)
		if err != nil {
			return fmt.Errorf("inspect working directory: %w", err)
		}
		if !info.IsDir() {
			return fmt.Errorf("working directory is not a directory: %s", absolute)
		}
		displayLabel := *label
		if displayLabel == "" {
			displayLabel = *key
		}
		if *publishEvents {
			if publish == nil {
				return errors.New("workspace event publishing is not configured")
			}
			if err := validateWorkspaceEventTenant(*organizationID, "created"); err != nil {
				return err
			}
		}
		request := workspaces.CreateRequest{
			Key: *key, Label: displayLabel, WorkingDirectory: absolute,
			Backend: workspaces.BackendKind(*backendName), Mode: mode,
		}
		if err := request.Validate(); err != nil {
			return err
		}
		backend, err := registry.Select(context.Background(), workspaces.Selection{Backend: request.Backend, Mode: mode})
		if err != nil {
			return err
		}
		request.Backend = backend.Kind()
		created, err := backend.Create(context.Background(), request)
		if err != nil {
			return fmt.Errorf("create %s workspace: %w", backend.Kind(), err)
		}
		if *publishEvents {
			if err := emitWorkspaceLifecycle(publish, *organizationID, *actorID, created, "created"); err != nil {
				return fmt.Errorf("workspace %s was created, but its lifecycle event was not published (do not retry create blindly): %w", created.ID, err)
			}
		}
		if *jsonOutput {
			encoder := json.NewEncoder(out)
			encoder.SetIndent("", "  ")
			if err := encoder.Encode(created); err != nil {
				return fmt.Errorf("workspace %s was created, but JSON output failed (do not retry create blindly): %w", created.ID, err)
			}
			return nil
		}
		if _, err := fmt.Fprintf(out, "Created %s workspace %s (%s) at %s\n", created.Backend, created.Label, created.ID, created.WorkingDirectory); err != nil {
			return fmt.Errorf("workspace %s was created, but output failed (do not retry create blindly): %w", created.ID, err)
		}
		return nil

	case "attach", "close":
		if len(args) < 2 {
			return fmt.Errorf("usage: dev-plane workspaces %s <workspace-id> --backend=<herdr|tmux|zellij>", action)
		}
		id := args[1]
		flags := flag.NewFlagSet("workspaces "+action, flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		backendName := flags.String("backend", "", "workspace backend")
		publishEvents := flags.Bool("publish-events", false, "publish tenant-scoped lifecycle event to NATS after successful close")
		organizationID := flags.String("organization-id", "", "tenant organization ID required with --publish-events")
		actorID := flags.String("actor-id", "", "optional actor ID for lifecycle event")
		if err := flags.Parse(args[2:]); err != nil || flags.NArg() != 0 || *backendName == "" {
			return fmt.Errorf("usage: dev-plane workspaces %s <workspace-id> --backend=<herdr|tmux|zellij>", action)
		}
		if *backendName == "auto" {
			return errors.New("attach and close require an explicit backend")
		}
		if action == "close" && *publishEvents {
			if publish == nil {
				return errors.New("workspace event publishing is not configured")
			}
			if err := validateWorkspaceEventTenant(*organizationID, "closed"); err != nil {
				return err
			}
		}
		mode := workspaces.ModeInteractive
		if *backendName == "tmux" {
			mode = workspaces.ModeHeadless
		}
		backend, err := registry.Select(context.Background(), workspaces.Selection{Backend: workspaces.BackendKind(*backendName), Mode: mode})
		if err != nil {
			return err
		}
		switch action {
		case "attach":
			// Herdr's CLI is opened after the workspace has been focused. tmux and
			// Zellij attach directly; they must not require an existing client.
			if backend.Kind() == workspaces.BackendHerdr {
				if err := backend.Focus(context.Background(), id); err != nil {
					return fmt.Errorf("focus Herdr workspace: %w", err)
				}
			}
			argv, err := backend.AttachCommand(id)
			if err != nil {
				return err
			}
			return attach(argv)
		case "close":
			if err := backend.Close(context.Background(), id); err != nil {
				return fmt.Errorf("close %s workspace: %w", backend.Kind(), err)
			}
			if *publishEvents {
				closed := workspaces.Workspace{ID: id, Backend: backend.Kind(), Status: workspaces.WorkspaceClosed}
				if err := emitWorkspaceLifecycle(publish, *organizationID, *actorID, closed, "closed"); err != nil {
					return fmt.Errorf("workspace %s was closed, but its lifecycle event was not published: %w", id, err)
				}
			}
			if _, err := fmt.Fprintf(out, "Closed %s workspace %s\n", backend.Kind(), id); err != nil {
				return fmt.Errorf("workspace %s was closed, but output failed (do not retry close blindly): %w", id, err)
			}
			return nil
		}
	}
	return fmt.Errorf("unknown workspaces subcommand: %s", action)
}

func parseWorkspaceMode(raw string) (workspaces.Mode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "interactive":
		return workspaces.ModeInteractive, nil
	case "headless":
		return workspaces.ModeHeadless, nil
	default:
		return "", fmt.Errorf("unsupported workspace mode %q (expected interactive or headless)", raw)
	}
}
