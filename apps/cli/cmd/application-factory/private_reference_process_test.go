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
		t.Fatal(err)
	}
	err = cmd.Wait()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 124 || out.Len() != 0 || ctx.Err() != nil {
		t.Fatalf("expected owned process timeout, got %v output=%q context=%v", err, out.String(), ctx.Err())
	}
}
