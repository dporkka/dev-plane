package main

import (
	"fmt"
	"os"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}

	switch args[0] {
	case "workspaces":
		if len(args) < 2 {
			return fmt.Errorf("usage: dev-plane workspaces <list|create|attach|close>")
		}
		return runWorkspaces(args[1:])
	case "agents":
		if len(args) < 2 || args[1] != "local" {
			return fmt.Errorf("usage: dev-plane agents local [--json]")
		}
		return runAgentsLocal(args[2:])
	case "inspect":
		return runInspect(args[1:])
	case "login":
		return runLogin(args[1:])
	case "tasks":
		if len(args) < 2 {
			return fmt.Errorf("usage: dev-plane tasks <list|get|create|readiness>")
		}
		switch args[1] {
		case "list":
			return runTasksList(args[2:])
		case "get":
			return runTasksGet(args[2:])
		case "readiness":
			return runTasksReadiness(args[2:])
		case "create":
			return runTasksCreate(args[2:])
		default:
			return fmt.Errorf("unknown tasks subcommand: %s", args[1])
		}
	case "runs":
		if len(args) < 2 {
			return fmt.Errorf("usage: dev-plane runs <list|logs>")
		}
		switch args[1] {
		case "list":
			return runRunsList(args[2:])
		case "logs":
			return runRunsLogs(args[2:])
		default:
			return fmt.Errorf("unknown runs subcommand: %s", args[1])
		}
	case "approvals":
		if len(args) < 2 {
			return fmt.Errorf("usage: dev-plane approvals <list|respond>")
		}
		switch args[1] {
		case "list":
			return runApprovalsList(args[2:])
		case "respond":
			return runApprovalsRespond(args[2:])
		default:
			return fmt.Errorf("unknown approvals subcommand: %s", args[1])
		}
	case "help", "--help", "-h":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command: %s", args[0])
	}
}

func printUsage() {
	fmt.Println(`dev-plane CLI

Usage:
  dev-plane agents local [--json]  (read-only local Herdr snapshot)
  dev-plane workspaces list [--backend auto|herdr|tmux|zellij] [--mode interactive|headless] [--json]
  dev-plane workspaces create --key=<key> [--label=<label>] [--cwd=<path>] [--backend=auto|herdr|tmux|zellij] [--mode=interactive|headless] [--json] [--publish-events --organization-id=<id>]
  dev-plane workspaces attach <workspace-id> --backend=<herdr|tmux|zellij>
  dev-plane workspaces close <workspace-id> --backend=<herdr|tmux|zellij> [--publish-events --organization-id=<id>]

  Workspace lifecycle events require NATS_URL and an explicit organization ID. Publishing is optional; it occurs only after the local operation succeeds.
  dev-plane inspect [--path=<repo>] [--json]
  dev-plane login --base-url=<url>
  dev-plane tasks list --project-id=<id>
  dev-plane tasks get <id>
  dev-plane tasks readiness <id>
  dev-plane tasks create --project-id=<id> --repository-id=<id> --title=<title> [--description=<desc>]
  dev-plane runs list --task-id=<id>
  dev-plane runs logs <id>
  dev-plane approvals list --org-id=<id>
  dev-plane approvals respond --response=approved|rejected <id>
  dev-plane help

Configuration is stored in ~/.config/dev-plane/config.json.`)
}
