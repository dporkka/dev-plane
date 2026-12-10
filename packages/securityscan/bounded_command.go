package securityscan

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

// Keep process exit and pipe EOF independent. exec.Cmd's WaitDelay can be
// masked by an ExitError, which is meaningful to scanners such as Semgrep.
func runBoundedScannerCommand(ctx context.Context, cmd *exec.Cmd) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close(); _ = writer.Close() }()
	cmd.Stdout = writer
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	abort := func() {
		if cmd.Cancel != nil {
			_ = cmd.Cancel()
		}
		_ = cmd.Process.Kill()
		_ = reader.Close()
	}
	if err = writer.Close(); err != nil {
		abort()
		_ = cmd.Wait()
		return nil, err
	}
	type readResult struct {
		data []byte
		err  error
	}
	reads := make(chan readResult, 1)
	go func() {
		var report boundedReport
		_, e := io.Copy(&report, reader)
		reads <- readResult{report.buffer.Bytes(), e}
	}()
	waits := make(chan error, 1)
	go func() { waits <- cmd.Wait() }()
	select {
	case output := <-reads:
		if output.err != nil {
			abort()
			<-waits
			return nil, output.err
		}
		select {
		case err = <-waits:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return output.data, err
		case <-ctx.Done():
			abort()
			<-waits
			return nil, ctx.Err()
		}
	case err = <-waits:
		timer := time.NewTimer(time.Second)
		defer timer.Stop()
		select {
		case output := <-reads:
			if output.err != nil {
				abort()
				return nil, output.err
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return output.data, err
		case <-timer.C:
			abort()
			<-reads
			return nil, errors.New("scanner output pipe did not close")
		case <-ctx.Done():
			abort()
			<-reads
			return nil, ctx.Err()
		}
	case <-ctx.Done():
		abort()
		<-waits
		<-reads
		return nil, ctx.Err()
	}
}
