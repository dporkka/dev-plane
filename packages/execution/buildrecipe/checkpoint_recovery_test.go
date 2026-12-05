package buildrecipe

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Simulate abrupt termination after a synced temporary file but before
// publication. An orphan must never become a valid completion record.
func TestCheckpointOrphanAfterProcessExit(t *testing.T) {
	if dir := os.Getenv("DEVPLANE_CHECKPOINT_CRASH_TEST_DIR"); dir != "" {
		f, err := os.OpenFile(filepath.Join(dir, ".checkpoint-crash-fixture"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			os.Exit(91)
		}
		if _, err := f.WriteString("partial checkpoint"); err != nil {
			os.Exit(92)
		}
		if err := f.Sync(); err != nil {
			os.Exit(93)
		}
		os.Exit(77)
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCheckpointOrphanAfterProcessExit$")
	cmd.Env = append(os.Environ(), "DEVPLANE_CHECKPOINT_CRASH_TEST_DIR="+dir)
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 77 {
		t.Fatalf("unexpected child exit: %v", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	d := strings.Repeat("a", 64)
	c := Checkpoint{RecipeDigest: d, Phase: "build", Package: "app", InputDigest: d, OutputDigest: d}
	id, err := c.Digest()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCheckpoint(root, id); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan incorrectly published: %v", err)
	}
	if err := StoreCheckpoint(root, c); err != nil {
		t.Fatal(err)
	}
	got, err := LoadCheckpoint(root, id)
	if err != nil || got != c {
		t.Fatalf("recovery failed: %+v %v", got, err)
	}
	if _, err := root.Stat(".checkpoint-crash-fixture"); err != nil {
		t.Fatal("orphan should remain for separately fenced cleanup")
	}
}
