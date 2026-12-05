package runtimes

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt-in test only: run inside a disposable container, never system Dinit.
// The test uses a fresh private service directory and control socket.
func TestNuOSDinitNative(t *testing.T) {
	if os.Getenv("NUOS_DINIT_NATIVE") != "1" {
		t.Skip("requires disposable Chimera/Dinit container")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	root := t.TempDir()
	m, c := serviceFixture()
	plan, err := RenderNuOSDinit(m, c)
	if err != nil {
		t.Fatal(err)
	}
	for name, contents := range plan.Files {
		if err = os.WriteFile(filepath.Join(root, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(root, "boot"), []byte("type = internal\n"), 0600); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(root, "control")
	cmd := exec.CommandContext(ctx, "dinit", "--user", "--services-dir", root, "--socket-path", socket, "boot")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	control := func(args ...string) (string, error) {
		out, e := exec.CommandContext(ctx, "dinitctl", append([]string{"-p", socket}, args...)...).CombinedOutput()
		return string(out), e
	}
	for i := 0; i < 100; i++ {
		if _, e := os.Stat(socket); e == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, args := range [][]string{{"start", "worker"}, {"is-started", "monitor"}, {"is-started", "logger"}, {"is-started", "worker"}, {"stop", "worker"}} {
		if out, e := control(args...); e != nil {
			t.Fatalf("%v: %s: %v", args, out, e)
		}
	}
	if out, e := control("is-started", "worker"); e == nil {
		t.Fatalf("worker still running: %s", out)
	}
	if out, e := control("start", "missing"); e == nil {
		t.Fatalf("missing service started: %s", out)
	}
	if out, e := control("shutdown"); e != nil && !strings.Contains(out, "Connection closed") {
		t.Fatalf("shutdown: %s %v", out, e)
	}
	if err = cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}
