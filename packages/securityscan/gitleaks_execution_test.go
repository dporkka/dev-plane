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

func TestGitleaksCleanupFailureIsNotSuccessful(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-denied fixture requires a non-root process")
	}
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Cleanup(func() {
		paths, err := filepath.Glob(filepath.Join(dir, "gitleaks-private-*", "locked"))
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
	script := `#!/bin/sh
set -eu
while [ $# -gt 0 ]; do if [ "$1" = --report-path ]; then shift; report=$1; fi; shift; done
printf '[]' > "$report"
mkdir "$TMPDIR/locked"
touch "$TMPDIR/locked/file"
chmod 500 "$TMPDIR/locked"
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	result, err := (&GitleaksScanner{binary: bin}).Scan(context.Background(), ScanRequest{WorkspacePath: dir})
	if result != nil || err == nil || !strings.Contains(err.Error(), "remove private scanner directory") {
		t.Fatalf("cleanup failure must fail scan: result=%v, err=%v", result, err)
	}
}

func TestGitleaksPreservesExecutionAndCleanupFailures(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Fatal("fixture requires non-root execution")
	}
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Cleanup(func() {
		paths, err := filepath.Glob(filepath.Join(dir, "gitleaks-private-*", "locked"))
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
	script := `#!/bin/sh
set -eu
mkdir "$TMPDIR/locked"
touch "$TMPDIR/locked/file"
chmod 500 "$TMPDIR/locked"
exit 2
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	result, err := (&GitleaksScanner{binary: bin}).Scan(context.Background(), ScanRequest{WorkspacePath: dir})
	if result != nil || err == nil || !strings.Contains(err.Error(), "remove private scanner directory") || !strings.Contains(err.Error(), "gitleaks scan execution failed") {
		t.Fatalf("expected both execution and cleanup errors: result=%v err=%v", result, err)
	}
}
