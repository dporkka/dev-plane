package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestPrivateReferenceProcessChild(t *testing.T) {
	mode := os.Getenv("FACTORY_TEST_PRIVATE_REFERENCE_CHILD")
	if mode == "" {
		return
	}
	if mode == "main-overflow" {
		os.Args = []string{os.Args[0], "verify-private-reference", digest([]byte(strings.Repeat("x", maxManifestBytes+1)))}
		main()
		os.Exit(0)
	}
	pin := digest([]byte(privateMetadataFixture))
	timeout := 3 * time.Second
	if mode == "stall" {
		timeout = 150 * time.Millisecond
	}
	if err := runPrivateReferenceProcess(os.Stdin, os.Stdout, pin, &referenceFake{}, timeout); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func referenceChild(ctx context.Context, mode string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPrivateReferenceProcessChild$")
	cmd.Env = append(os.Environ(), "FACTORY_TEST_PRIVATE_REFERENCE_CHILD="+mode)
	return cmd
}

func TestPrivateReferenceInheritedPipe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := referenceChild(ctx, "complete")
	cmd.Stdin = strings.NewReader(privateMetadataFixture)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("valid inherited pipe rejected: %v %s", err, out)
	}
	var receipt privateReferenceReceipt
	if err = json.Unmarshal(out, &receipt); err != nil || receipt.Status != "metadata-verified" || receipt.GenerationAuthorized || receipt.DeploymentAuthorized {
		t.Fatalf("invalid receipt: %v %s", err, out)
	}
}

func TestPrivateReferenceInheritedPipeStall(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := referenceChild(ctx, "stall")
	var out bytes.Buffer
	cmd.Stdout = &out
	pipe, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pipe.Close()
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err = pipe.Write([]byte("{")); err != nil {
		cancel()
		waitErr := cmd.Wait()
		t.Fatalf("stall pipe write failed: %v; child wait: %v", err, waitErr)
	}
	err = cmd.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 124 || out.Len() != 0 || ctx.Err() != nil {
		t.Fatalf("expected owned process timeout, got %v output=%q context=%v", err, out.String(), ctx.Err())
	}
}

func TestPrivateReferenceActualMainOverflowOpenPipe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := referenceChild(ctx, "main-overflow")
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	pipe, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pipe.Close() }()
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err = pipe.Write(bytes.Repeat([]byte("x"), maxManifestBytes+1)); err != nil {
		cancel()
		waitErr := cmd.Wait()
		t.Fatalf("overflow pipe write failed: %v; child wait: %v; stderr: %q", err, waitErr, stderr.String())
	}
	err = cmd.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || out.Len() != 0 || ctx.Err() != nil || !strings.Contains(stderr.String(), "size or digest mismatch") {
		t.Fatalf("overflow not rejected before EOF: %v %q %q", err, out.String(), stderr.String())
	}
}

type budgetReader struct {
	*strings.Reader
	observed time.Time
}

func (r *budgetReader) Read(p []byte) (int, error) {
	if r.observed.IsZero() {
		r.observed = time.Now()
	}
	return r.Reader.Read(p)
}

type budgetCheckingAPI struct {
	referenceFake
	started *time.Time
	timeout time.Duration
}

func (a *budgetCheckingAPI) get(ctx context.Context, endpoint string, out any) error {
	deadline, ok := ctx.Deadline()
	if !ok || a.started.IsZero() || deadline.After(a.started.Add(a.timeout)) {
		return errors.New("metadata timeout restarted after reading input")
	}
	return a.referenceFake.get(ctx, endpoint, out)
}

func TestPrivateReferenceMetadataUsesRemainingInputBudget(t *testing.T) {
	reader := &budgetReader{Reader: strings.NewReader(privateMetadataFixture)}
	budget := 3 * time.Second
	api := &budgetCheckingAPI{started: &reader.observed, timeout: budget}
	var out bytes.Buffer
	if err := runPrivateReferenceProcess(reader, &out, digest([]byte(privateMetadataFixture)), api, budget); err != nil {
		t.Fatal(err)
	}
	if api.calls != 3 || out.Len() == 0 {
		t.Fatalf("expected verified receipt, got calls=%d output=%q", api.calls, out.String())
	}
}
