package gateway

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

func TestNuggitReceiptsPostgres(t *testing.T) {
	socket := os.Getenv("NUGGIT_PG_TEST_SOCKET")
	if socket == "" {
		t.Skip("requires isolated Nuggit PostgreSQL fixture")
	}
	if !filepath.IsAbs(socket) || !strings.HasPrefix(filepath.Base(filepath.Dir(socket)), "nuggit-pg.") || filepath.Base(socket) != "socket" || strings.ContainsAny(socket, " '\\") {
		t.Fatal("unsafe fixture socket")
	}
	db, err := sql.Open("postgres", "host="+socket+" port=5432 dbname=nuggit_ciqual sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var name string
	if err = db.QueryRowContext(ctx, "SELECT current_database()").Scan(&name); err != nil || name != "nuggit_ciqual" {
		t.Fatalf("fixture identity: %s %v", name, err)
	}
	if _, err = db.ExecContext(ctx, nuggitReceiptPilotSchema); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO nuggit_pilot.bindings (instance, repository, tenant) VALUES ('forge-a','acme/app','tenant-a'),('forge-b','acme/app','tenant-b')"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "CREATE ROLE nuggit_ingest LOGIN; GRANT USAGE ON SCHEMA nuggit_pilot TO nuggit_ingest; GRANT SELECT ON nuggit_pilot.bindings TO nuggit_ingest; GRANT SELECT, INSERT ON nuggit_pilot.receipts TO nuggit_ingest"); err != nil {
		t.Fatal(err)
	}
	runtime, err := sql.Open("postgres", "host="+socket+" port=5432 dbname=nuggit_ciqual user=nuggit_ingest sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	var principal string
	if err = runtime.QueryRowContext(ctx, "SELECT current_user").Scan(&principal); err != nil || principal != "nuggit_ingest" {
		t.Fatalf("runtime identity: %s %v", principal, err)
	}
	scope := NuggitReceiptScope{Instance: "forge-a", Repository: fixtureRepo, Tenant: "tenant-a"}
	ingest := func(s NuggitReceiptScope, body string) (int, error) {
		return IngestNuggitBatch(ctx, runtime, signedNuggitRequest(body), fixtureSecret, s)
	}
	count := func() int {
		t.Helper()
		var n int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM nuggit_pilot.receipts").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	batch := "[" + fixtureEvent + "]"
	t.Run("concurrent replay only inserts once", func(t *testing.T) {
		var wg sync.WaitGroup
		results := make(chan int, 8)
		errs := make(chan error, 8)
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); n, e := ingest(scope, batch); results <- n; errs <- e }()
		}
		wg.Wait()
		close(results)
		close(errs)
		sum := 0
		for n := range results {
			sum += n
		}
		for e := range errs {
			if e != nil {
				t.Fatal(e)
			}
		}
		if sum != 1 || count() != 1 {
			t.Fatalf("insertions %d rows %d", sum, count())
		}
	})
	t.Run("conflicting replay rolls back entire batch", func(t *testing.T) {
		first := strings.Replace(fixtureEvent, "refs/heads/main", "refs/heads/other", 1)
		conflict := strings.Replace(fixtureEvent, strings.Repeat("2", 40), strings.Repeat("3", 40), 1)
		n, e := ingest(scope, "["+first+","+conflict+"]")
		if e == nil || n != 0 || count() != 1 {
			t.Fatalf("conflict: %d %v rows=%d", n, e, count())
		}
	})
	t.Run("wrong tenant denied", func(t *testing.T) {
		wrong := scope
		wrong.Tenant = "tenant-b"
		n, e := ingest(wrong, batch)
		if e == nil || n != 0 || count() != 1 {
			t.Fatalf("wrong tenant: %d %v", n, e)
		}
	})
	t.Run("separate instance identity and uint64", func(t *testing.T) {
		other := NuggitReceiptScope{Instance: "forge-b", Repository: fixtureRepo, Tenant: "tenant-b"}
		n, e := ingest(other, batch)
		if e != nil || n != 1 || count() != 2 {
			t.Fatalf("other instance: %d %v", n, e)
		}
		high := strings.Replace(fixtureEvent, `"42"`, `"18446744073709551615"`, 1)
		n, e = ingest(scope, "["+high+"]")
		if e != nil || n != 1 || count() != 3 {
			t.Fatalf("uint64: %d %v", n, e)
		}
	})
	t.Run("runtime cannot rewrite receipts or bindings", func(t *testing.T) {
		for _, q := range []string{"DELETE FROM nuggit_pilot.receipts", "UPDATE nuggit_pilot.receipts SET payload='{}'", "UPDATE nuggit_pilot.bindings SET tenant='other'"} {
			if _, e := runtime.ExecContext(ctx, q); e == nil {
				t.Fatalf("unauthorized SQL allowed: %s", q)
			}
		}
		if count() != 3 {
			t.Fatal("receipt count changed")
		}
	})
	t.Run("authenticated scope is mandatory", func(t *testing.T) {
		req := signedNuggitRequest(batch)
		req.Header.Del("X-Walgit-Signature")
		n, e := IngestNuggitBatch(ctx, runtime, req, fixtureSecret, scope)
		if e == nil || n != 0 || count() != 3 {
			t.Fatalf("unsigned: %d %v", n, e)
		}
	})
}
