package securityscan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// GitleaksScanner adapts the Gitleaks secret detection tool.
type GitleaksScanner struct {
	binary string
}

// NewGitleaksScanner creates a new Gitleaks scanner adapter.
func NewGitleaksScanner() *GitleaksScanner {
	return &GitleaksScanner{binary: "gitleaks"}
}

// Name returns the scanner name.
func (s *GitleaksScanner) Name() string {
	return "gitleaks"
}

// IsAvailable returns true if the gitleaks binary is in PATH.
func (s *GitleaksScanner) IsAvailable() bool {
	_, err := exec.LookPath(s.binary)
	return err == nil
}

// Scan runs gitleaks detect on the workspace.
func (s *GitleaksScanner) Scan(ctx context.Context, req ScanRequest) (result *ScanResult, scanErr error) {
	if !s.IsAvailable() {
		return nil, fmt.Errorf("gitleaks is not installed; install from https://github.com/gitleaks/gitleaks")
	}

	start := time.Now()
	workspace, err := filepath.Abs(req.WorkspacePath)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace: %w", err)
	}

	privateDir, err := os.MkdirTemp("", "gitleaks-private-*")
	if err != nil {
		return nil, fmt.Errorf("create private scanner directory: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(privateDir); err != nil {
			result = nil
			scanErr = errors.Join(scanErr, fmt.Errorf("remove private scanner directory: %w", err))
		}
	}()
	reportPath := filepath.Join(privateDir, "report.json")

	args := []string{
		"detect",
		"--source", workspace,
		"--redact=100",
		"--exit-code=0",
		"--report-format", "json",
		"--report-path", reportPath,
	}
	if len(req.Files) > 0 {
		// Gitleaks doesn't support per-file scanning directly;
		// it scans the entire source path.
		args = append(args, "--no-git")
	}

	cmd := exec.CommandContext(ctx, s.binary, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + privateDir, "TMPDIR=" + privateDir, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "LANG=C"}
	cmd.Dir = privateDir
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("gitleaks scan interrupted: %w", ctx.Err())
		}
		return nil, fmt.Errorf("gitleaks scan execution failed: %w", err)
	}
	duration := time.Since(start)
	report, readErr := os.ReadFile(reportPath)
	if readErr != nil {
		return nil, fmt.Errorf("read gitleaks report: %w", readErr)
	}
	if trimmed := bytes.TrimSpace(report); len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, fmt.Errorf("gitleaks report is not a JSON array")
	}
	findings, err := parseGitleaksJSON(report)
	if err != nil {
		return nil, err
	}

	return &ScanResult{
		ScannerName: s.Name(),
		Findings:    findings,
		Summary:     buildSummary(findings, len(req.Files)),
		Duration:    duration,
	}, nil
}
