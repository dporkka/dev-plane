//go:build linux

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestHandoffCLIRejectsFIFOWithoutBlocking(t *testing.T) {
	if os.Getenv("FACTORY_FIFO_TEST") == "1" {
		err := run([]string{"handoff", os.Getenv("FACTORY_FIFO_PATH"), "/irrelevant", "local/example", strings.Repeat("a", 40)}, strings.NewReader(scaffoldManifest), &bytes.Buffer{})
		if err == nil {
			os.Exit(2)
		}
		os.Exit(0)
	}
	fifo := filepath.Join(t.TempDir(), "receipt.fifo")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHandoffCLIRejectsFIFOWithoutBlocking$")
	cmd.Env = append(os.Environ(), "FACTORY_FIFO_TEST=1", "FACTORY_FIFO_PATH="+fifo)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		<-done
		t.Fatal("FIFO blocked receipt read")
	}
}
