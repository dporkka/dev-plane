//go:build unix

package hostbudget

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// A dedicated process group ensures the guard's subprocesses cannot continue
// consuming resources after cancellation of the admission probe.
func runProbe(ctx context.Context, path string, args ...string) error {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	return cmd.Run()
}
