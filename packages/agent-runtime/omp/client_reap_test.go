package omp

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"
)

// Only this test-owned subprocess is launched; no provider or network calls.
func TestReapHelperProcess(t *testing.T) {
	if os.Getenv("DEV_PLANE_OMP_REAP_FIXTURE") != "1" {
		return
	}
	memory := make([]byte, 16<<20)
	for i := 0; i < len(memory); i += 4096 {
		memory[i] = 1
	}
	fmt.Println("{\"type\":\"ready\",\"protocolVersion\":1}")
	if os.Getenv("DEV_PLANE_OMP_REAP_MALFORMED") == "1" {
		fmt.Println("malformed-json")
	}
	for {
		time.Sleep(time.Second)
		runtime.KeepAlive(memory)
	}
}

func reapFixture(t *testing.T, malformed bool) *StdioClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	mode := "0"
	if malformed {
		mode = "1"
	}
	c, err := NewStdioClient(ctx, StdioConfig{Binary: os.Args[0],
		Args: []string{"-test.run=^TestReapHelperProcess$"},
		Env:  map[string]string{"DEV_PLANE_OMP_REAP_FIXTURE": "1", "DEV_PLANE_OMP_REAP_MALFORMED": mode}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Emergency cleanup for the uncorrected parent during RED, not a product fix.
		_ = c.Close()
		if c.cmd.ProcessState == nil {
			_, _ = c.cmd.Process.Wait()
		}
	})
	return c
}

func TestCloseReapsOwnedProcess(t *testing.T) {
	c := reapFixture(t, false)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if c.cmd.ProcessState == nil {
		t.Fatal("Close killed but did not reap child")
	}
}

func TestMalformedFrameReapsOwnedProcess(t *testing.T) {
	c := reapFixture(t, true)
	select {
	case <-c.closed:
	case <-time.After(4 * time.Second):
		t.Fatal("malformed frame did not close client")
	}
	// Close joins any transport-triggered shutdown before returning.
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if c.cmd.ProcessState == nil {
		t.Fatal("transport failure did not reap child")
	}
}

func TestConcurrentCloseReapsOnce(t *testing.T) {
	c := reapFixture(t, false)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = c.Close() }()
	}
	wg.Wait()
	if c.cmd.ProcessState == nil {
		t.Fatal("concurrent Close did not reap child")
	}
}
