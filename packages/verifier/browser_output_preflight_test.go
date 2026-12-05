package verifier

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ai-dev-control-plane/runtimes"
)

type browserGitRuntime struct {
	fakeRuntime
	repo string
}

func (r *browserGitRuntime) ExecuteCommand(ctx context.Context, s string, cmd runtimes.Command) (*runtimes.CommandResult, error) {
	if len(cmd.Args) > 1 && cmd.Args[0] == "git" && cmd.Args[1] == "check-ignore" {
		r.commands = append(r.commands, cmd)
		c := exec.CommandContext(ctx, "git", append([]string{"-C", r.repo}, cmd.Args[1:]...)...)
		b, e := c.CombinedOutput()
		if e == nil {
			return &runtimes.CommandResult{Stdout: string(b)}, nil
		}
		if x, ok := e.(*exec.ExitError); ok {
			return &runtimes.CommandResult{ExitCode: x.ExitCode(), Stdout: string(b)}, nil
		}
		return nil, e
	}
	return r.fakeRuntime.ExecuteCommand(ctx, s, cmd)
}
func TestBrowserOutputPreflightRealGit(t *testing.T) {
	for _, tc := range []struct {
		name, ignore  string
		tracked, want bool
	}{{"ignored", "artifacts/\n", false, true}, {"unignored", "", false, false}, {"tracked", "artifacts/\n", true, false}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			git := func(args ...string) {
				t.Helper()
				if b, e := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); e != nil {
					t.Fatalf("%v: %s", e, b)
				}
			}
			git("init", "-q")
			if e := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(tc.ignore), 0600); e != nil {
				t.Fatal(e)
			}
			if tc.tracked {
				if e := os.MkdirAll(filepath.Join(dir, "artifacts"), 0700); e != nil {
					t.Fatal(e)
				}
				if e := os.WriteFile(filepath.Join(dir, "artifacts/report.txt"), []byte("tracked"), 0600); e != nil {
					t.Fatal(e)
				}
				git("add", "-f", "artifacts/report.txt")
			}
			command := "browser-check"
			r := &browserGitRuntime{repo: dir, fakeRuntime: fakeRuntime{config: []byte("version: 1\nverification:\n  browser:\n    browser:\n      command: browser-check\n      report_path: artifacts/report.txt\nwork:\n  isolation: worktree\n  max_parallel_cost: 1\n"), files: map[string][]byte{"artifacts/report.txt": []byte("ok")}, headResponses: []string{"head456", "head456"}}}
			store := &fakeStore{}
			item := verifyingWorkItem()
			item.RequiredGates = []string{"browser"}
			_, e := New(r, store).Verify(context.Background(), Request{SessionID: "s", WorkItem: item, CandidateHead: "head456"})
			if tc.want {
				if e != nil {
					t.Fatal(e)
				}
				return
			}
			if e == nil || !strings.Contains(e.Error(), "ignored") {
				t.Fatalf("expected preflight denial: %v", e)
			}
			for _, c := range r.commands {
				if c.Command == command {
					t.Fatal("browser command executed before denial")
				}
			}
		})
	}
}
