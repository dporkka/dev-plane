package gateway

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func snapshotFixture() NuggitSnapshotCandidate {
	return NuggitSnapshotCandidate{
		Scope:       NuggitReceiptScope{Instance: "forge-a", Repository: "acme/app", Tenant: "tenant-a"},
		PriorCursor: 2, RetainedFrom: 5, Sequence: 9, ManifestSHA256: strings.Repeat("a", 64),
		Refs: []NuggitSnapshotRef{{Name: "refs/heads/main", OID: strings.Repeat("1", 40)}, {Name: "refs/tags/v1", OID: strings.Repeat("2", 40)}},
	}
}

func TestNuggitSnapshotCanonicalIdentity(t *testing.T) {
	a := snapshotFixture()
	h, err := a.Digest()
	if err != nil || len(h) != 64 {
		t.Fatalf("digest %s %v", h, err)
	}
	a.Refs[0], a.Refs[1] = a.Refs[1], a.Refs[0]
	if got, err := a.Digest(); err != nil || got != h {
		t.Fatal("ordering changed identity")
	}
	for _, change := range []func(*NuggitSnapshotCandidate){
		func(c *NuggitSnapshotCandidate) { c.Scope.Tenant = "other" },
		func(c *NuggitSnapshotCandidate) { c.Sequence++ },
		func(c *NuggitSnapshotCandidate) { c.PriorCursor++ },
		func(c *NuggitSnapshotCandidate) { c.ManifestSHA256 = strings.Repeat("b", 64) },
		func(c *NuggitSnapshotCandidate) { c.Refs[0].OID = strings.Repeat("3", 40) },
	} {
		c := snapshotFixture()
		change(&c)
		if got, err := c.Digest(); err != nil || got == h {
			t.Fatalf("unbound candidate: %s %v", got, err)
		}
	}
}

func TestNuggitSnapshotRejectsAmbiguousEvidence(t *testing.T) {
	for _, change := range []func(*NuggitSnapshotCandidate){
		func(c *NuggitSnapshotCandidate) { c.RetainedFrom = 3 },
		func(c *NuggitSnapshotCandidate) { c.Sequence = 3 },
		func(c *NuggitSnapshotCandidate) { c.PriorCursor = ^uint64(0) },
		func(c *NuggitSnapshotCandidate) { c.ManifestSHA256 = "invalid" },
		func(c *NuggitSnapshotCandidate) { c.Refs = append(c.Refs, c.Refs[0]) },
		func(c *NuggitSnapshotCandidate) { c.Refs[0].OID = strings.Repeat("0", 40) },
		func(c *NuggitSnapshotCandidate) { c.Refs[0].Name = "HEAD" },
		func(c *NuggitSnapshotCandidate) { c.Refs[0].OID = strings.Repeat("a", 64) },
	} {
		c := snapshotFixture()
		change(&c)
		if _, err := c.Digest(); err == nil {
			t.Fatalf("invalid evidence accepted: %+v", c)
		}
	}
	c := snapshotFixture()
	c.Refs = nil
	if _, err := c.Digest(); err != nil {
		t.Fatalf("empty authoritative direct-ref snapshot must be representable: %v", err)
	}
}

func TestNuggitSnapshotPostgres(t *testing.T) {
	socket := os.Getenv("NUGGIT_PG_TEST_SOCKET")
	if socket == "" {
		t.Skip("requires isolated Nuggit PostgreSQL fixture")
	}
	if !filepath.IsAbs(socket) || !strings.HasPrefix(filepath.Base(filepath.Dir(socket)), "nuggit-pg.") || filepath.Base(socket) != "socket" || strings.ContainsAny(socket, " '\\") {
		t.Fatal("unsafe fixture socket")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dsn := "host=" + socket + " port=5432 dbname=nuggit_snapshot_ciqual sslmode=disable"
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err = db.QueryRowContext(ctx, "SELECT current_database()").Scan(&name); err != nil || name != "nuggit_snapshot_ciqual" {
		t.Fatalf("fixture identity %s %v", name, err)
	}
	setup := nuggitReceiptPilotSchema + "\n" + nuggitSnapshotPilotSchema + `
 INSERT INTO nuggit_pilot.bindings(instance,repository,tenant) VALUES ('forge-a','acme/app','tenant-a');
 CREATE ROLE nuggit_snapshot_writer LOGIN;
 CREATE ROLE nuggit_snapshot_approver LOGIN;
 GRANT USAGE ON SCHEMA nuggit_pilot TO nuggit_snapshot_writer,nuggit_snapshot_approver;
 GRANT SELECT ON nuggit_pilot.bindings,nuggit_pilot.snapshot_candidates TO nuggit_snapshot_writer;
 GRANT INSERT ON nuggit_pilot.snapshot_candidates TO nuggit_snapshot_writer;
 GRANT SELECT ON nuggit_pilot.snapshot_candidates,nuggit_pilot.baseline_approvals TO nuggit_snapshot_approver;
 GRANT INSERT(instance,repository,tenant,digest,reason) ON nuggit_pilot.baseline_approvals TO nuggit_snapshot_approver;
 `
	if _, err = db.ExecContext(ctx, setup); err != nil {
		t.Fatal(err)
	}
	openRole := func(role string) *sql.DB {
		t.Helper()
		d, e := sql.Open("postgres", dsn+" user="+role)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _ = d.Close() })
		var got string
		if e = d.QueryRowContext(ctx, "SELECT current_user").Scan(&got); e != nil || got != role {
			t.Fatalf("role %s %v", got, e)
		}
		return d
	}
	writer := openRole("nuggit_snapshot_writer")
	approver := openRole("nuggit_snapshot_approver")
	c := snapshotFixture()
	digest, err := RecordNuggitSnapshot(ctx, writer, c.Scope, c)
	if err != nil {
		t.Fatal(err)
	}
	if again, e := RecordNuggitSnapshot(ctx, writer, c.Scope, c); e != nil || again != digest {
		t.Fatalf("idempotent: %s %v", again, e)
	}
	wrong := c.Scope
	wrong.Tenant = "wrong"
	if _, e := RecordNuggitSnapshot(ctx, writer, wrong, c); e == nil {
		t.Fatal("wrong scope accepted")
	}
	changed := c
	changed.Refs = append([]NuggitSnapshotRef(nil), c.Refs...)
	changed.Refs[0].OID = strings.Repeat("3", 40)
	if _, e := RecordNuggitSnapshot(ctx, writer, c.Scope, changed); e == nil {
		t.Fatal("conflicting observation at same baseline accepted")
	}
	if e := ApproveNuggitSnapshot(ctx, writer, c.Scope, digest, "fixture explicit history loss"); e == nil {
		t.Fatal("writer approved baseline")
	}
	if e := ApproveNuggitSnapshot(ctx, approver, c.Scope, strings.Repeat("b", 64), "fixture"); e == nil {
		t.Fatal("unrecorded digest approved")
	}
	if e := ApproveNuggitSnapshot(ctx, approver, c.Scope, digest, "fixture explicit history loss"); e != nil {
		t.Fatal(e)
	}
	var by, reason string
	if e := db.QueryRowContext(ctx, "SELECT approved_by,reason FROM nuggit_pilot.baseline_approvals WHERE digest=$1", digest).Scan(&by, &reason); e != nil || by != "nuggit_snapshot_approver" || reason != "fixture explicit history loss" {
		t.Fatalf("approval %s %s %v", by, reason, e)
	}
	if _, e := approver.ExecContext(ctx, "UPDATE nuggit_pilot.baseline_approvals SET approved_by='fake'"); e == nil {
		t.Fatal("approval rewrite")
	}
	if _, e := writer.ExecContext(ctx, "DELETE FROM nuggit_pilot.snapshot_candidates"); e == nil {
		t.Fatal("evidence deletion")
	}
	if _, e := approver.ExecContext(ctx, "INSERT INTO nuggit_pilot.baseline_approvals(instance,repository,tenant,digest,reason,approved_by) VALUES('forge-a','acme/app','tenant-a',$1,'x','fake')", digest); e == nil {
		t.Fatal("forged approval identity")
	}
	var count int
	if e := db.QueryRowContext(ctx, "SELECT count(*) FROM nuggit_pilot.receipts").Scan(&count); e != nil || count != 0 {
		t.Fatalf("invented historical events %d %v", count, e)
	}
}

// Persisted v1 identities must survive refactors of the canonical encoder.
func TestNuggitSnapshotV1GoldenVector(t *testing.T) {
	c := snapshotFixture()
	c.PriorCursor = 9007199254740993
	c.RetainedFrom = 9007199254740995
	c.Sequence = ^uint64(0)
	c.Refs[0].Name = "refs/heads/release\"candidate"
	const wantPayload = `{"Version":"nuggit-baseline-v1","Scope":{"Instance":"forge-a","Repository":"acme/app","Tenant":"tenant-a"},"PriorCursor":"9007199254740993","RetainedFrom":"9007199254740995","Sequence":"18446744073709551615","ManifestSHA256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Refs":[{"Name":"refs/heads/release\"candidate","OID":"1111111111111111111111111111111111111111"},{"Name":"refs/tags/v1","OID":"2222222222222222222222222222222222222222"}]}`
	const wantDigest = "50d3f42c03e08c32e9ab2fb87ced069382c79c39f92f2e244005c8305fc27316"
	payload, digest, err := c.canonical()
	if err != nil {
		t.Fatal(err)
	}
	if string(payload) != wantPayload || digest != wantDigest {
		t.Fatalf("v1 identity drift: payload=%s digest=%s", payload, digest)
	}
	c.Refs[0], c.Refs[1] = c.Refs[1], c.Refs[0]
	if got, err := c.Digest(); err != nil || got != wantDigest {
		t.Fatalf("permutation changed v1 identity: %s %v", got, err)
	}
}
