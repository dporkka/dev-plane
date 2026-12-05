package main

import (
	"strings"
	"testing"
)

func TestRunRejectsUnsafeListenBeforeCredentials(t *testing.T) {
	t.Setenv("CHECKPOINT_VERIFIER_DATABASE_URL", "")
	for _, addr := range []string{"0.0.0.0:9443", "localhost:9443", "[::]:9443", "invalid"} {
		if err := run(addr); err == nil || !strings.Contains(err.Error(), "literal loopback") {
			t.Fatalf("%s: %v", addr, err)
		}
	}
	if err := run("127.0.0.1:0"); err == nil || !strings.Contains(err.Error(), "database configuration required") {
		t.Fatal(err)
	}
}
