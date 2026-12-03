package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Each helper is an owned child of the test, never an actual provider.
func TestCodexShutdownHelper(t *testing.T) {
	mode := os.Getenv("DEV_PLANE_CODEX_SHUTDOWN_FIXTURE")
	if mode == "" {
		return
	}
	if mode == "graceful" {
		interrupts := make(chan os.Signal, 1)
		signal.Notify(interrupts, os.Interrupt)
		go func() { <-interrupts; os.Exit(0) }()
	} else {
		signal.Ignore(os.Interrupt)
	}
	// Self-exit is a hard backstop for the broken baseline; a regression cannot
	// strand this fixture indefinitely.
	time.AfterFunc(5*time.Second, func() { os.Exit(0) })
	memory := make([]byte, 24*1024*1024)
	for i := 0; i < len(memory); i += 4096 {
		memory[i] = 1
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var message wireMessage
		if json.Unmarshal(scanner.Bytes(), &message) != nil {
			os.Exit(2)
		}
		switch message.Method {
		case "initialize":
			if mode != "no-init" {
				fmt.Printf("{\"jsonrpc\":\"2.0\",\"id\":%s,\"result\":{}}\n", message.ID)
			}
		case "lose-output":
			_ = os.Stdout.Close()
		}
	}
	runtime.KeepAlive(memory)
	// Deliberately ignore stdin EOF as well as Interrupt.
	for {
		time.Sleep(time.Second)
	}
}

func shutdownFixtureConfig(mode string) StdioConfig {
	return StdioConfig{
		Binary: os.Args[0],
		Args:   []string{"-test.run=^TestCodexShutdownHelper$"},
		Env: map[string]string{
			"DEV_PLANE_CODEX_SHUTDOWN_FIXTURE": mode,
			// The race runtime otherwise sleeps one second even on os.Exit(0),
			// longer than the graceful interrupt deadline. Keep instrumentation
			// enabled; remove only the race runtime's artificial exit delay.
			"GORACE": strings.TrimSpace(os.Getenv("GORACE") + " atexit_sleep_ms=0"),
		},
	}
}

func TestCodexCloseBoundsConcurrentUncooperativeChild(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := NewStdioClient(ctx, shutdownFixtureConfig("ignore"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	pid := c.cmd.Process.Pid
	if runtime.GOOS == "linux" {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				t.Logf("owned child pid=%d %s", pid, line)
			}
		}
	}
	start := time.Now()
	const callers = 8
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- c.Close() }()
	}
	wg.Wait()
	close(errs)
	elapsed := time.Since(start)
	t.Logf("concurrent Close elapsed=%s", elapsed)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if elapsed > 3*time.Second {
		t.Errorf("Close exceeded shutdown budget: %s", elapsed)
	}
	if c.cmd.ProcessState == nil {
		t.Error("exec.Cmd.Wait did not record a reaped process")
	}
	if runtime.GOOS == "linux" {
		if _, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); !os.IsNotExist(err) {
			t.Errorf("owned child still has a proc entry: %v", err)
		} else {
			t.Log("owned child proc entry absent after shutdown")
		}
	}
}

func TestCodexEOFBoundsUncooperativeChild(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := NewStdioClient(ctx, shutdownFixtureConfig("ignore"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Now()
	if err := c.Notify(ctx, "lose-output", nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.closed:
	case <-ctx.Done():
		t.Fatal("reader did not report EOF")
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start)
	t.Logf("EOF-owned Close elapsed=%s", elapsed)
	if elapsed > 3*time.Second {
		t.Errorf("EOF cleanup exceeded shutdown budget: %s", elapsed)
	}
	if c.cmd.ProcessState == nil {
		t.Error("exec.Cmd.Wait did not record a reaped process")
	}
}

func TestCodexInitializeCancellationBoundsUncooperativeChild(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	start := time.Now()
	c, err := NewStdioClient(ctx, shutdownFixtureConfig("no-init"))
	if c != nil {
		_ = c.Close()
		t.Fatal("unexpected initialized client")
	}
	if err == nil {
		t.Fatal("expected initialize cancellation")
	}
	elapsed := time.Since(start)
	t.Logf("cancelled initialize elapsed=%s", elapsed)
	if elapsed > 3*time.Second {
		t.Errorf("failed initialize cleanup exceeded shutdown budget: %s", elapsed)
	}
}

func TestCodexCloseAllowsCooperativeInterrupt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.Interrupt unsupported on Windows subprocesses")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, err := NewStdioClient(ctx, shutdownFixtureConfig("graceful"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if c.cmd.ProcessState == nil || !c.cmd.ProcessState.Success() {
		t.Fatalf("cooperative child not reaped with successful exit: %v", c.cmd.ProcessState)
	}
}
