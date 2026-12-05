package securityscan

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"
)

// TrivyScanner adapts the Trivy vulnerability scanner.
type TrivyScanner struct {
	binary string
}

// NewTrivyScanner creates a new Trivy scanner adapter.
func NewTrivyScanner() *TrivyScanner {
	return &TrivyScanner{binary: "trivy"}
}

// Name returns the scanner name.
func (s *TrivyScanner) Name() string {
	return "trivy"
}

// IsAvailable returns true if the trivy binary is in PATH.
func (s *TrivyScanner) IsAvailable() bool {
	_, err := exec.LookPath(s.binary)
	return err == nil
}

// Scan runs trivy filesystem scan on the workspace.
func (s *TrivyScanner) Scan(ctx context.Context, req ScanRequest) (*ScanResult, error) {
	if !s.IsAvailable() {
		return nil, fmt.Errorf("trivy is not installed; install from https://aquasecurity.github.io/trivy")
	}

	start := time.Now()

	// Build command arguments
	args := []string{
		"fs",
		"--scanners", "vuln,secret,misconfig",
		"--exit-code", "0",
		"--format", "json",
		"", // replaced with absolute workspace by the runner
	}

	output, exit, err := runLegacyScanner(ctx, s.binary, args, req.WorkspacePath)
	if err != nil {
		return nil, err
	}
	if exit != 0 {
		return nil, fmt.Errorf("scanner execution failed with exit %d", exit)
	}

	duration := time.Since(start)

	var envelope struct {
		Results json.RawMessage `json:"Results"`
	}
	if json.Unmarshal(output, &envelope) != nil || !isJSONArray(envelope.Results) {
		return nil, fmt.Errorf("trivy report missing results array")
	}
	findings, err := parseTrivyJSON(output)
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
