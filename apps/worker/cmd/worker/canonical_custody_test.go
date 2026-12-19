package main

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkerRejectsUnqualifiedCanonicalPlacementBeforeOpeningDatabase(t *testing.T) {
	for _, name := range []string{
		"DEV_PLANE_CANONICAL_PLACEMENT_CONFIG",
		"DEV_PLANE_CANONICAL_PLACEMENT_URL",
		"DEV_PLANE_CANONICAL_PLACEMENT_CREDENTIALS",
	} {
		t.Run(name, func(t *testing.T) {
			for _, key := range []string{
				"DEV_PLANE_CANONICAL_PLACEMENT_CONFIG",
				"DEV_PLANE_CANONICAL_PLACEMENT_URL",
				"DEV_PLANE_CANONICAL_PLACEMENT_CREDENTIALS",
			} {
				t.Setenv(key, "")
			}
			t.Setenv(name, "requested")
			dbPath := filepath.Join(t.TempDir(), "must-not-open.sqlite")
			argv, flags := os.Args, flag.CommandLine
			t.Cleanup(func() { os.Args, flag.CommandLine = argv, flags })
			os.Args = []string{"worker", "-db", dbPath, "-nats", "nats://127.0.0.1:1", "-workspace-runtime", "local"}
			flag.CommandLine = flag.NewFlagSet("worker", flag.ContinueOnError)
			flag.CommandLine.SetOutput(io.Discard)
			if code := runWorker(); code != 1 {
				t.Fatalf("unqualified canonical worker should refuse startup, got %d", code)
			}
			if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
				t.Fatalf("canonical startup touched database before refusing: %v", err)
			}
		})
	}
}
