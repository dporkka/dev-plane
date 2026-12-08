package securityscan

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"
)

// SemgrepScanner adapts the Semgrep static analysis tool.
type SemgrepScanner struct {
	binary string
}

// NewSemgrepScanner creates a new Semgrep scanner adapter.
func NewSemgrepScanner() *SemgrepScanner {
	return &SemgrepScanner{binary: "semgrep"}
}

// Name returns the scanner name.
func (s *SemgrepScanner) Name() string {
	return "semgrep"
}

// IsAvailable returns true if the semgrep binary is in PATH.
func (s *SemgrepScanner) IsAvailable() bool {
	_, err := exec.LookPath(s.binary)
	return err == nil
}

// Scan runs semgrep on the workspace.
func (s *SemgrepScanner) Scan(ctx context.Context, req ScanRequest) (*ScanResult, error) {
	if !s.IsAvailable() {
		return nil, fmt.Errorf("semgrep is not installed; install from https://semgrep.dev")
	}

	start := time.Now()

	// Build command arguments
	args := []string{
		"--config", "auto",
		"--json",
		"--error",
		"", // replaced with absolute workspace by the runner
	}

	output, exit, err := runLegacyScanner(ctx, s.binary, args, req.WorkspacePath)
	if err != nil {
		return nil, err
	}
	if exit != 0 && exit != 1 {
		return nil, fmt.Errorf("scanner execution failed with exit %d", exit)
	}

	duration := time.Since(start)

	var envelope struct {
		Results json.RawMessage `json:"results"`
		Errors  json.RawMessage `json:"errors"`
	}
	if json.Unmarshal(output, &envelope) != nil || !isJSONArray(envelope.Results) || !isJSONArray(envelope.Errors) {
		return nil, fmt.Errorf("semgrep report missing results or errors array")
	}
	var scanErrors []json.RawMessage
	if json.Unmarshal(envelope.Errors, &scanErrors) != nil || len(scanErrors) > 0 {
		return nil, fmt.Errorf("semgrep reported incomplete analysis")
	}
	findings, err := parseSemgrepJSON(output)
	if err != nil {
		return nil, err
	}

	if (exit == 1) != (len(findings) > 0) {
		return nil, fmt.Errorf("semgrep exit/result mismatch")
	}
	return &ScanResult{
		ScannerName: s.Name(),
		Findings:    findings,
		Summary:     buildSummary(findings, len(req.Files)),
		Duration:    duration,
	}, nil
}
