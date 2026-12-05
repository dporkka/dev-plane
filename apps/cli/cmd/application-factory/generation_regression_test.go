package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func TestGenerateReservedGoModuleNamesFailBeforeWriting(t *testing.T) {
	for _, name := range []string{"con", "prn", "aux", "nul", "com1", "com9", "lpt1", "lpt9"} {
		t.Run(name, func(t *testing.T) {
			parent := t.TempDir()
			manifest := strings.Replace(scaffoldManifest, "inventory-demo", name, 1)
			if _, err := generate(strings.NewReader(manifest), parent); err == nil {
				t.Fatal("accepted reserved Go module path")
			}
			entries, err := os.ReadDir(parent)
			if err != nil || len(entries) != 0 {
				t.Fatalf("unexpected files %v %v", entries, err)
			}
		})
	}
}

type failingReceiptWriter struct{}

func (failingReceiptWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestReceiptFailureRemovesGeneratedWorkspace(t *testing.T) {
	parent := t.TempDir()
	err := run([]string{"generate", parent}, strings.NewReader(scaffoldManifest), failingReceiptWriter{})
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("expected receipt write failure, got %v", err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatalf("orphaned workspace %v %v", entries, err)
	}
}
