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
		{"oversized report", `head -c 33554433 /dev/zero`, true},
		{"null report", `printf 'null'`, true},
		{"valid report", `test "$report" = - || exit 2; printf '[]'; printf 'sensitive-example' >&2`, false},
		{"sanitized environment", `test -z "$SECURITYSCAN_TEST_TOKEN" || exit 2; printf '[]'`, false},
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

func TestGitleaksRejectsEmptyWorkspace(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "scanner")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nwhile [ $# -gt 0 ]; do if [ \"$1\" = --report-path ]; then shift; if [ \"$1\" = - ]; then printf '[]'; else printf '[]' > \"$1\"; fi; fi; shift; done\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := (&GitleaksScanner{binary: bin}).Scan(context.Background(), ScanRequest{}); err == nil {
		t.Fatal("empty workspace accepted")
	}
}

func TestGitleaksSharedRunnerCleanupPreservesFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Fatal("requires non-root fixture")
	}
	for _, tc := range []struct{ name, body, expected string }{
		{"successful process", "printf '[]'", ""},
		{"failed process", "exit 2", "exit 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			t.Cleanup(func() {
				paths, err := filepath.Glob(filepath.Join(dir, "scanner-private-*", "locked"))
				if err != nil {
					t.Error(err)
				}
				for _, path := range paths {
					if err := os.Chmod(path, 0700); err != nil {
						t.Error(err)
					}
				}
			})
			bin := filepath.Join(dir, "scanner")
			script := "#!/bin/sh\nset -eu\nmkdir \"$TMPDIR/locked\"\ntouch \"$TMPDIR/locked/file\"\nchmod 500 \"$TMPDIR/locked\"\n" + tc.body + "\n"
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			result, err := (&GitleaksScanner{binary: bin}).Scan(context.Background(), ScanRequest{WorkspacePath: dir})
			if result != nil || err == nil || !strings.Contains(err.Error(), "remove private scanner directory") || (tc.expected != "" && !strings.Contains(err.Error(), tc.expected)) {
				t.Fatalf("expected cleanup and original failure: result=%v err=%v", result, err)
			}
		})
	}
}
