//go:build unix

package main

import (
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestBrokenStdoutPipeCleansWorkspace(t *testing.T) {
	if os.Getenv("FACTORY_TEST_BROKEN_PIPE") == "1" {
		os.Args = []string{"application-factory", "generate", os.Getenv("FACTORY_TEST_PARENT")}
		main()
		return
	}
	parent := t.TempDir()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = reader.Close(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Close() }()
	cmd := exec.Command(os.Args[0], "-test.run=^TestBrokenStdoutPipeCleansWorkspace$")
	cmd.Env = append(os.Environ(), "FACTORY_TEST_BROKEN_PIPE=1", "FACTORY_TEST_PARENT="+parent)
	cmd.Stdin = strings.NewReader(scaffoldManifest)
	cmd.Stdout = writer
	cmd.Stderr = io.Discard
	if err = cmd.Run(); err == nil {
		t.Fatal("expected CLI failure on broken pipe")
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatalf("orphaned workspace %v %v", entries, err)
	}
}
