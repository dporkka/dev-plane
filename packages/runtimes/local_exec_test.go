package runtimes

import (
	"context"
	"testing"
)

func TestLocalExecuteCommandReportsStartFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		dir string
		cmd Command
	}{
		"missing workspace directory": {dir: "/nonexistent-workspace", cmd: Command{Command: "false", UnsafeShell: true}},
		"missing executable":          {dir: ".", cmd: Command{Args: []string{"pytest"}}},
	} {
		t.Run(name, func(t *testing.T) {
			if name == "missing executable" {
				t.Setenv("PATH", "")
			}
			p := NewLocalProvider(".")
			p.sessions["s"] = &localSession{status: "ready", worktreePath: tc.dir}

			result, err := p.ExecuteCommand(context.Background(), "s", tc.cmd)
			if err == nil {
				t.Fatalf("ExecuteCommand() = %+v, want an error", result)
			}
		})
	}
}
