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

const maxLegacyReport = 32 << 20

type boundedReport struct {
	buffer   bytes.Buffer
	overflow bool
}

func (b *boundedReport) Write(p []byte) (int, error) {
	if len(p) > maxLegacyReport-b.buffer.Len() {
		b.overflow = true
		return 0, errors.New("scanner report exceeds limit")
	}
	return b.buffer.Write(p)
}
func isJSONArray(raw []byte) bool { b := bytes.TrimSpace(raw); return len(b) > 0 && b[0] == '[' }

// runLegacyScanner limits inherited environment and report size. It is not
// filesystem or network isolation and is not a trusted admission boundary.
func runLegacyScanner(ctx context.Context, binary string, args []string, workspace string) (output []byte, exit int, scanErr error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, -1, err
	}
	if len(args) == 0 || args[len(args)-1] != "" {
		return nil, -1, errors.New("invalid scanner argument layout")
	}
	if workspace == "" {
		return nil, -1, errors.New("workspace is required")
	}
	abs, err := filepath.Abs(workspace)
	if err != nil {
		return nil, -1, err
	}
	dir, err := os.MkdirTemp("", "scanner-private-*")
	if err != nil {
		return nil, -1, err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			output = nil
			if scanErr == nil && exit != 0 {
				scanErr = fmt.Errorf("scanner execution exited with exit %d", exit)
			}
			exit = -1
			scanErr = errors.Join(scanErr, fmt.Errorf("remove private scanner directory: %w", err))
		}
	}()
	args = append(append([]string(nil), args[:len(args)-1]...), abs)
	cmd := exec.CommandContext(ctx, binary, args...)
	configureScannerProcess(cmd)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir, "LANG=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
	output, err = runBoundedScannerCommand(ctx, cmd)
	if ctx.Err() != nil {
		return nil, -1, ctx.Err()
	}
	if err != nil {
		var exited *exec.ExitError
		if !errors.As(err, &exited) {
			return nil, -1, fmt.Errorf("scanner process failed: %w", err)
		}
		exit = exited.ExitCode()
	}
	return output, exit, nil
}
