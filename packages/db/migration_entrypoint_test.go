package db

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGuardedMigrationMakeEntrypoints(t *testing.T) {
	url := "file:" + filepath.Join(t.TempDir(), "legacy.db")
	database, err := New(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()
	checkLegacy027Custody(t, database)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	for _, target := range []string{"migrate", "migrate-down"} {
		cmd := exec.CommandContext(ctx, "make", target, "DATABASE_URL="+url)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK="+filepath.Join(root, "go.work"))
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), ErrFactoryMigrationCustody.Error()) {
			t.Fatalf("%s bypassed or failed to reach custody guard: %v\n%s", target, err, out)
		}
	}
	var n int
	if err = database.QueryRow("SELECT COUNT(*) FROM agentvault_outbox WHERE task_id='legacy'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("outbox custody lost: %d %v", n, err)
	}
	if err = database.QueryRow("SELECT COUNT(*) FROM goose_db_version WHERE version_id>27").Scan(&n); err != nil || n != 0 {
		t.Fatalf("ledger advanced: %d %v", n, err)
	}
}

func TestGuardedMigrationMakeCanonical(t *testing.T) {
	url := "file:" + filepath.Join(t.TempDir(), "canonical.db")
	database, err := New(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	run := func(target string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "make", target, "DATABASE_URL="+url)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK="+filepath.Join(root, "go.work"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", target, err, out)
		}
	}
	version := func() int64 {
		t.Helper()
		var v int64
		if err := database.QueryRow("SELECT MAX(version_id) FROM goose_db_version WHERE is_applied=TRUE").Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	run("migrate")
	before := version()
	if before < 36 {
		t.Fatalf("fresh migration incomplete: %d", before)
	}
	run("migrate-down")
	if after := version(); after >= before {
		t.Fatalf("rollback did not reduce version: %d -> %d", before, after)
	}
	run("migrate")
	if after := version(); after != before {
		t.Fatalf("migration replay did not restore version: %d -> %d", before, after)
	}
}
