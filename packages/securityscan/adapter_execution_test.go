package securityscan

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLegacyAdapterExecutionSafety(t *testing.T) {
	for _, tc := range []struct {
		scanner, body string
		fail          bool
	}{
		{"trivy", `printf '{"Results":[]}'; exit 2`, true},
		{"trivy", `exit 0`, true},
		{"trivy", `printf '{}'`, true},
		{"trivy", `printf '{"Results":null}'`, true},
		{"trivy", `printf '{"Results":[]}'; printf 'synthetic-sensitive-stderr' >&2`, false},
		{"trivy", `test -z "$SCANNER_TEST_TOKEN" || exit 2; printf '{"Results":[]}'`, false},
		{"semgrep", `exit 1`, true},
		{"semgrep", `printf '{"results":[],"errors":[]}'; exit 1`, true},
		{"semgrep", `printf '{"results":[],"errors":[{}]}'`, true},
		{"semgrep", `printf '{"results":[]}'`, true},
		{"semgrep", `printf '{"results":[],"errors":[]}'; printf 'synthetic-sensitive-stderr' >&2`, false},
		{"semgrep", `test -z "$SCANNER_TEST_TOKEN" || exit 2; printf '{"results":[],"errors":[]}'`, false},
		{"semgrep", `printf '{"results":[{"check_id":"test","path":"x.go","extra":{"severity":"ERROR"}}],"errors":[]}'; exit 1`, false},
	} {
		t.Run(tc.scanner+"/"+tc.body, func(t *testing.T) {
			t.Setenv("SCANNER_TEST_TOKEN", "synthetic-token")
			dir := t.TempDir()
			bin := filepath.Join(dir, "scanner")
			if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+tc.body+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			var scanner Scanner
			if tc.scanner == "trivy" {
				scanner = &TrivyScanner{binary: bin}
			} else {
				scanner = &SemgrepScanner{binary: bin}
			}
			result, err := scanner.Scan(context.Background(), ScanRequest{WorkspacePath: dir})
			if (err != nil) != tc.fail {
				t.Fatalf("expected failure=%v, got %v", tc.fail, err)
			}
			if result != nil && result.RawOutput != "" {
				t.Fatal("raw output retained")
			}
			if err != nil && strings.Contains(err.Error(), "synthetic-sensitive-stderr") {
				t.Fatal("stderr retained")
			}
		})
	}
}

func TestLegacyReportLimit(t *testing.T) {
	var report boundedReport
	chunk := make([]byte, 1<<20)
	for i := 0; i < 32; i++ {
		if _, err := report.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := report.Write([]byte{1}); err == nil {
		t.Fatal("oversized report accepted")
	}
	if _, ok := any(&report).(interface {
		ReadFrom(io.Reader) (int64, error)
	}); ok {
		t.Fatal("ReadFrom can bypass bounded writer")
	}
}

func TestLegacyScannerDescendantPipeIsBounded(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "scanner")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 8 &\nprintf '{\"Results\":[]}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := (&TrivyScanner{binary: bin}).Scan(ctx, ScanRequest{WorkspacePath: dir}); err == nil {
		t.Fatal("incomplete child process accepted")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("descendant pipe blocked scanner cancellation")
	}
}

func TestLegacyFindingsExitWithOpenPipeRejected(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "scanner")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 8 &\nprintf '{\"results\":[{\"check_id\":\"test\",\"path\":\"x.go\",\"extra\":{\"severity\":\"ERROR\"}}],\"errors\":[]}'\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	if _, err := (&SemgrepScanner{binary: bin}).Scan(ctx, ScanRequest{WorkspacePath: dir}); err == nil {
		t.Fatal("incomplete report accepted on findings exit")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("descendant output pipe not bounded")
	}
}
