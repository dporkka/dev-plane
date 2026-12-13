//go:build linux

package securityscan

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func generationFixture(t *testing.T, pub ed25519.PublicKey, priv ed25519.PrivateKey, gen string) (*PreparedDatabaseSnapshot, DatabaseExecutionPin) {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, e := z.Create("TEST-1.json")
	if e != nil {
		t.Fatal(e)
	}
	body := []byte(`{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"},"versions":["1.0.0"]}]}`)
	if _, e = w.Write(body); e != nil {
		t.Fatal(e)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(b.Bytes())
	now := time.Now().UTC()
	m := DatabaseSnapshotManifest{Version: 1, Source: "https://example.invalid/npm/all.zip", Generation: gen, SHA256: hex.EncodeToString(h[:]), CompressedBytes: int64(b.Len()), ExpandedBytes: int64(len(body)), Records: 1, IssuedAt: now, ExpiresAt: now.Add(time.Hour)}
	raw, e := json.Marshal(m)
	if e != nil {
		t.Fatal(e)
	}
	sig := ed25519.Sign(priv, append([]byte(databaseManifestDomain), raw...))
	dir := t.TempDir()
	if e = os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	s, e := PrepareDatabaseSnapshot(context.Background(), dir, bytes.NewReader(b.Bytes()), raw, sig, DatabaseSnapshotPolicy{Source: m.Source, PublicKey: pub, MaxCompressedBytes: 1 << 20, MaxExpandedBytes: 1 << 20, MaxRecords: 10, MaxAge: time.Hour})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, DatabaseExecutionPin{Generation: gen, ManifestSHA256: DatabaseAuthorizationSHA256(raw, pub)}
}

func TestDatabaseGenerationLedgerPersistence(t *testing.T) {
	ctx := context.Background()
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	s, pin := generationFixture(t, pub, priv, "100")
	p := DatabaseGenerationPolicy{Source: s.manifest.Source, AuthorityKey: pub, MinimumGeneration: 100}
	dir := t.TempDir()
	if e = os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e = AdvanceDatabaseGeneration(ctx, dir, s, pin, p); e == nil {
		t.Fatal("missing ledger silently bootstrapped")
	}
	if e = InitializeDatabaseGeneration(ctx, dir, s, pin, p); e != nil {
		t.Fatal(e)
	}
	if e = InitializeDatabaseGeneration(ctx, dir, s, pin, p); e != nil {
		t.Fatal("exact initialization retry failed", e)
	}
	if e = AdvanceDatabaseGeneration(ctx, dir, s, pin, p); e != nil {
		t.Fatal(e)
	}
	old, oldPin := generationFixture(t, pub, priv, "99")
	if e = AdvanceDatabaseGeneration(ctx, dir, old, oldPin, p); e == nil {
		t.Fatal("below floor admitted")
	}
	next, nextPin := generationFixture(t, pub, priv, "101")
	if e = InitializeDatabaseGeneration(ctx, dir, next, nextPin, p); e == nil {
		t.Fatal("different initialization accepted")
	}
	if e = AdvanceDatabaseGeneration(ctx, dir, next, nextPin, p); e != nil {
		t.Fatal(e)
	}
	if e = AdvanceDatabaseGeneration(ctx, dir, s, pin, p); e == nil {
		t.Fatal("rollback across reopen admitted")
	}
	conflict, conflictPin := generationFixture(t, pub, priv, "101")
	if e = AdvanceDatabaseGeneration(ctx, dir, conflict, conflictPin, p); e == nil {
		t.Fatal("conflicting authorization for same generation admitted")
	}
	otherPub, otherPriv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	other, otherPin := generationFixture(t, otherPub, otherPriv, "102")
	if e = AdvanceDatabaseGeneration(ctx, dir, other, otherPin, p); e == nil {
		t.Fatal("replacement authority admitted")
	}
	malformed, malformedPin := generationFixture(t, pub, priv, "0102")
	if e = AdvanceDatabaseGeneration(ctx, dir, malformed, malformedPin, p); e == nil {
		t.Fatal("noncanonical generation admitted")
	}
	a, ap := generationFixture(t, pub, priv, "102")
	b, bp := generationFixture(t, pub, priv, "103")
	aDone, bDone := make(chan error, 1), make(chan error, 1)
	go func() { aDone <- AdvanceDatabaseGeneration(ctx, dir, a, ap, p) }()
	go func() { bDone <- AdvanceDatabaseGeneration(ctx, dir, b, bp, p) }()
	aErr, bErr := <-aDone, <-bDone
	if bErr != nil {
		t.Fatal("highest concurrent advance failed", bErr)
	}
	if aErr != nil && aErr.Error() != "database generation rollback rejected" {
		t.Fatal("unexpected concurrent rejection", aErr)
	}
	raw, e := os.ReadFile(filepath.Join(dir, "current.json"))
	if e != nil {
		t.Fatal(e)
	}
	var state databaseGenerationState
	if e = json.Unmarshal(raw, &state); e != nil || state.Generation != 103 || state.AuthorizationSHA256 != bp.ManifestSHA256 {
		t.Fatal("concurrent highest generation not persisted", e)
	}
	if e = AdvanceDatabaseGeneration(ctx, dir, b, bp, p); e != nil {
		t.Fatal("highest generation missing", e)
	}
	if e = AdvanceDatabaseGeneration(ctx, dir, a, ap, p); e == nil {
		t.Fatal("concurrent rollback admitted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if e = AdvanceDatabaseGeneration(canceled, dir, b, bp, p); e == nil {
		t.Fatal("canceled operation admitted")
	}
	// Hold an independent file descriptor lock and verify a competing
	// admission attempt stops at its deadline without altering the state.
	lock, e := os.OpenFile(filepath.Join(dir, "ledger.lock"), os.O_RDWR, 0600)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = lock.Close() }()
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); e != nil {
		t.Fatal(e)
	}
	waiting, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	e = AdvanceDatabaseGeneration(waiting, dir, b, bp, p)
	if !errors.Is(e, context.DeadlineExceeded) {
		t.Fatalf("lock wait did not honor deadline: %v", e)
	}
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "current.json"), []byte("broken"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = AdvanceDatabaseGeneration(ctx, dir, b, bp, p); e == nil {
		t.Fatal("corrupt ledger silently reset")
	}
}

// Model the two persisted filesystem states at the interrupted-publication
// boundaries. This is not a power-loss test or administrative recovery API.
func TestDatabaseGenerationInterruptedPublication(t *testing.T) {
	ctx := context.Background()
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	s, pin := generationFixture(t, pub, priv, "100")
	p := DatabaseGenerationPolicy{Source: s.manifest.Source, AuthorityKey: pub, MinimumGeneration: 100}
	t.Run("committed state but sync error", func(t *testing.T) {
		dir := t.TempDir()
		if e := os.Chmod(dir, 0700); e != nil {
			t.Fatal(e)
		}
		failure := errors.New("fixture directory sync failure")
		e := recordDatabaseGenerationWithSync(ctx, dir, s, pin, p, true, func(root *os.Root) error {
			if _, e := root.Stat("current.json"); e != nil {
				t.Fatal("record not yet published", e)
			}
			return failure
		})
		if !errors.Is(e, failure) {
			t.Fatal("publication error not retained", e)
		}
		if e = InitializeDatabaseGeneration(ctx, dir, s, pin, p); e != nil {
			t.Fatal("exact retry did not reconcile committed state", e)
		}
	})
	t.Run("advanced state but sync error", func(t *testing.T) {
		dir := t.TempDir()
		if e := os.Chmod(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e := InitializeDatabaseGeneration(ctx, dir, s, pin, p); e != nil {
			t.Fatal(e)
		}
		next, nextPin := generationFixture(t, pub, priv, "101")
		failure := errors.New("fixture advance sync failure")
		e := recordDatabaseGenerationWithSync(ctx, dir, next, nextPin, p, false, func(root *os.Root) error {
			raw, e := root.ReadFile("current.json")
			if e != nil {
				t.Fatal(e)
			}
			var state databaseGenerationState
			if e = json.Unmarshal(raw, &state); e != nil || state.Generation != 101 || state.AuthorizationSHA256 != nextPin.ManifestSHA256 {
				t.Fatal("advanced state not published", e)
			}
			return failure
		})
		if !errors.Is(e, failure) {
			t.Fatal("advance sync failure not retained", e)
		}
		if e = AdvanceDatabaseGeneration(ctx, dir, next, nextPin, p); e != nil {
			t.Fatal("exact advance retry failed", e)
		}
		if e = AdvanceDatabaseGeneration(ctx, dir, s, pin, p); e == nil {
			t.Fatal("older generation accepted after failed sync")
		}
	})
	t.Run("two-link interrupted initialization fails closed", func(t *testing.T) {
		dir := t.TempDir()
		if e := os.Chmod(dir, 0700); e != nil {
			t.Fatal(e)
		}
		if e := InitializeDatabaseGeneration(ctx, dir, s, pin, p); e != nil {
			t.Fatal(e)
		}
		current, pending := filepath.Join(dir, "current.json"), filepath.Join(dir, ".pending-test-interrupted")
		if e := os.Link(current, pending); e != nil {
			t.Fatal(e)
		}
		before, e := os.ReadFile(current)
		if e != nil {
			t.Fatal(e)
		}
		if e = InitializeDatabaseGeneration(ctx, dir, s, pin, p); e == nil || e.Error() != "invalid generation ledger state" {
			t.Fatal("interrupted two-link state was not rejected", e)
		}
		next, nextPin := generationFixture(t, pub, priv, "101")
		if e = AdvanceDatabaseGeneration(ctx, dir, next, nextPin, p); e == nil || e.Error() != "invalid generation ledger state" {
			t.Fatal("advance bypassed interrupted state", e)
		}
		after, e := os.ReadFile(current)
		if e != nil || !bytes.Equal(before, after) {
			t.Fatal("persisted state changed", e)
		}
		a, e := os.Stat(current)
		if e != nil {
			t.Fatal(e)
		}
		b, e := os.Stat(pending)
		if e != nil || !os.SameFile(a, b) {
			t.Fatal("interrupted evidence not retained", e)
		}
		// This test owns the exact synthetic link; production recovery remains
		// a trusted administrator operation with independent high-water evidence.
		if e = os.Remove(pending); e != nil {
			t.Fatal(e)
		}
		if e = InitializeDatabaseGeneration(ctx, dir, s, pin, p); e != nil {
			t.Fatal("retry after fixture-only repair", e)
		}
	})
}
