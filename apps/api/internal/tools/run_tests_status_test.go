package tools

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestRunTestsReportsStatus(t *testing.T) {
	cases := []struct {
		name       string
		input      string
		wantStatus string
		wantPassed bool
	}{
		{"no test command detected", `{}`, "unverified", false},
		{"command succeeds", `{"command":"exit 0"}`, "passed", true},
		{"command fails", `{"command":"exit 1"}`, "failed", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wt := &WorkspaceTools{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
			workspace := t.TempDir()
			if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("no manifest"), 0o600); err != nil {
				t.Fatal(err)
			}
			output, err := wt.RunTests(context.Background(), workspace, json.RawMessage(tc.input))
			if err != nil {
				t.Fatalf("RunTests: %v", err)
			}
			var got map[string]any
			if err := json.Unmarshal(output, &got); err != nil {
				t.Fatal(err)
			}
			if got["status"] != tc.wantStatus || got["passed"] != tc.wantPassed {
				t.Fatalf("status = %v, passed = %v; want %s, %v", got["status"], got["passed"], tc.wantStatus, tc.wantPassed)
			}
		})
	}
}
