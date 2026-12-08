//go:build unix

package securityscan

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func cancelScannerGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}
func configureScannerProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return cancelScannerGroup(cmd) }
	cmd.WaitDelay = time.Second
}
