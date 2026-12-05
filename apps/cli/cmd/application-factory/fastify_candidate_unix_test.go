//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestFoundationVerificationRejectsSpecialLocalFiles(t *testing.T) {
	for _, kind := range []string{"symlink", "fifo"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "LICENSE")
			if kind == "fifo" {
				if err := syscall.Mkfifo(file, 0600); err != nil {
					t.Fatal(err)
				}
			} else {
				target := filepath.Join(dir, "other")
				if err := os.WriteFile(target, []byte("license"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, file); err != nil {
					t.Fatal(err)
				}
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			if _, err := verifyFoundationPins(rootedFoundationFS{root}); err == nil {
				t.Fatal("accepted nonregular candidate file")
			}
		})
	}
}
