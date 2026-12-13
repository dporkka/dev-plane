//go:build !unix

package securityscan

import (
	"os/exec"
	"time"
)

func cancelScannerGroup(cmd *exec.Cmd) error { return cmd.Process.Kill() }
func configureScannerProcess(cmd *exec.Cmd)  { cmd.WaitDelay = time.Second }
