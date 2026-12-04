package gateway

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Opt-in qualification using the actual Rust HTTP transport compiled from the
// producer sources. The fixture deliberately loses one acknowledgement after
// commit; the retry must deduplicate both already committed chunks.
func TestNuggitRustWirePostgres(t *testing.T) {
	socket, producer := os.Getenv("NUGGIT_PG_TEST_SOCKET"), os.Getenv("NUGGIT_RUST_PRODUCER")
	if socket == "" || producer == "" {
		t.Skip("requires disposable PostgreSQL and compiled Rust wire fixture")
	}
	if !filepath.IsAbs(socket) || !strings.HasPrefix(filepath.Base(filepath.Dir(socket)), "nuggit-pg.") || filepath.Base(socket) != "socket" || strings.ContainsAny(socket, " '\\") || !filepath.IsAbs(producer) {
		t.Fatal("unsafe fixture configuration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	dsn := "host=" + socket + " port=5432 dbname=nuggit_wire_ciqual sslmode=disable"
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err = db.QueryRowContext(ctx, "SELECT current_database()").Scan(&name); err != nil || name != "nuggit_wire_ciqual" {
		t.Fatalf("fixture identity: %s %v", name, err)
	}
	if _, err = db.ExecContext(ctx, nuggitReceiptPilotSchema); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO nuggit_pilot.bindings(instance,repository,tenant) VALUES ('wire-forge','acme/wire','wire-tenant'); CREATE ROLE nuggit_wire_ingest LOGIN; GRANT USAGE ON SCHEMA nuggit_pilot TO nuggit_wire_ingest; GRANT SELECT ON nuggit_pilot.bindings TO nuggit_wire_ingest; GRANT SELECT, INSERT ON nuggit_pilot.receipts TO nuggit_wire_ingest"); err != nil {
		t.Fatal(err)
	}
	runtime, err := sql.Open("postgres", dsn+" user=nuggit_wire_ingest")
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	var principal string
	if err = runtime.QueryRowContext(ctx, "SELECT current_user").Scan(&principal); err != nil || principal != "nuggit_wire_ingest" {
		t.Fatalf("runtime identity: %s %v", principal, err)
	}
	scope := NuggitReceiptScope{Instance: "wire-forge", Repository: "acme/wire", Tenant: "wire-tenant"}
	var calls, insertions atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		if r.ContentLength <= 0 || r.ContentLength > nuggitBatchLimit {
			t.Errorf("body length %d", r.ContentLength)
			http.Error(w, "invalid body", 400)
			return
		}
		n, e := IngestNuggitBatch(r.Context(), runtime, r, "fixture-wire-secret", scope)
		if e != nil {
			t.Errorf("ingest request %d: %v", call, e)
			http.Error(w, "ingest failed", 500)
			return
		}
		insertions.Add(int32(n))
		if call == 2 {
			http.Error(w, "simulated lost acknowledgement after commit", 503)
			return
		}
		w.WriteHeader(204)
	}))
	defer srv.Close()
	cmd := exec.CommandContext(ctx, producer, srv.URL)
	cmd.Env = append(os.Environ(), "NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Rust producer failed: %v: %s", err, out)
	}
	t.Logf("Rust transport: %s", out)
	var rows int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM nuggit_pilot.receipts WHERE instance='wire-forge' AND repository='acme/wire' AND tenant='wire-tenant'").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 5 || insertions.Load() != 3 || rows != 3 {
		t.Fatalf("calls=%d inserts=%d rows=%d", calls.Load(), insertions.Load(), rows)
	}
}
