package securityscan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitleaksExecutionSafety(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		wantError    bool
	}{
		{"failed process", "exit 2", true},
		{"missing report", "exit 0", true},
		{"null report", `printf 'null' > "$report"`, true},
		{"valid report", `printf '[]' > "$report"; printf 'sensitive-example'`, false},
		{"sanitized environment", `test -z "$SECURITYSCAN_TEST_TOKEN" || exit 2; printf '[]' > "$report"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SECURITYSCAN_TEST_TOKEN", "synthetic-test-secret")
			dir := t.TempDir()
			bin := filepath.Join(dir, "scanner")
			script := "#!/bin/sh\nwhile [ $# -gt 0 ]; do if [ \"$1\" = --report-path ]; then shift; report=$1; fi; shift; done\n" + tc.script + "\n"
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			result, err := (&GitleaksScanner{binary: bin}).Scan(context.Background(), ScanRequest{WorkspacePath: dir})
			if (err != nil) != tc.wantError {
				t.Fatalf("unexpected result: %v", err)
			}
			if result != nil && strings.Contains(result.RawOutput, "sensitive-example") {
				t.Fatal("raw scanner output persisted")
			}
		})
	}
}
