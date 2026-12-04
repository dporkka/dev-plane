package securityscan

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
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
func (s *GitleaksScanner) Scan(ctx context.Context, req ScanRequest) (*ScanResult, error) {
	if !s.IsAvailable() {
		return nil, fmt.Errorf("gitleaks is not installed; install from https://github.com/gitleaks/gitleaks")
	}

	start := time.Now()
	args := []string{"detect", "--redact=100", "--exit-code=0", "--report-format", "json", "--report-path", "-"}
	if len(req.Files) > 0 {
		args = append(args, "--no-git")
	}
	args = append(args, "--source", "")
	report, exit, err := runLegacyScanner(ctx, s.binary, args, req.WorkspacePath)
	if err != nil {
		return nil, err
	}
	if exit != 0 {
		return nil, fmt.Errorf("gitleaks execution failed with exit %d", exit)
	}
	duration := time.Since(start)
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
