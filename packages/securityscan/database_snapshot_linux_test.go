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
	"io"
	"os"
	"testing"
	"testing/synctest"
	"time"
)

func TestPrepareDatabaseSnapshot(t *testing.T) {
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
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(b.Bytes())
	now := time.Now().UTC().Truncate(time.Second)
	m := DatabaseSnapshotManifest{Version: 1, Source: "https://example.invalid/npm/all.zip", Generation: "fixture-1", SHA256: hex.EncodeToString(h[:]), CompressedBytes: int64(b.Len()), ExpandedBytes: int64(len(body)), Records: 1, IssuedAt: now, ExpiresAt: now.Add(time.Hour)}
	p := DatabaseSnapshotPolicy{Source: m.Source, PublicKey: pub, MaxCompressedBytes: 1 << 20, MaxExpandedBytes: 1 << 20, MaxRecords: 10, MaxAge: 2 * time.Hour}
	for _, tc := range []string{"valid", "wrong signature", "wrong digest", "wrong count", "stale", "wrong source", "oversized", "short", "trailing", "canceled"} {
		t.Run(tc, func(t *testing.T) {
			m := m
			p := p
			input := append([]byte(nil), b.Bytes()...)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch tc {
			case "wrong digest":
				m.SHA256 = hex.EncodeToString(make([]byte, 32))
			case "wrong count":
				m.Records = 2
			case "stale":
				m.IssuedAt = now.Add(-3 * time.Hour)
				m.ExpiresAt = now.Add(-time.Hour)
			case "wrong source":
				m.Source = "https://other.invalid/all.zip"
			case "oversized":
				p.MaxCompressedBytes = 1
			case "short":
				input = input[:len(input)-1]
			case "trailing":
				input = append(input, 1)
			case "canceled":
				cancel()
			}
			raw, e := json.Marshal(m)
			if e != nil {
				t.Fatal(e)
			}
			sig := ed25519.Sign(priv, append([]byte(databaseManifestDomain), raw...))
			if tc == "wrong signature" {
				sig[0] ^= 1
			}
			dir := t.TempDir()
			if e = os.Chmod(dir, 0700); e != nil {
				t.Fatal(e)
			}
			s, e := PrepareDatabaseSnapshot(ctx, dir, bytes.NewReader(input), raw, sig, p)
			if tc != "valid" {
				if e == nil {
					_ = s.Close()
					t.Fatal("untrusted snapshot admitted")
				}
			} else {
				if e != nil {
					t.Fatal(e)
				}
				defer func() { _ = s.Close() }()
				pin := DatabaseExecutionPin{Generation: m.Generation, ManifestSHA256: s.authorizationSHA256}
				if e = s.verifyExecutionPin(pin, time.Now()); e != nil {
					t.Fatal(e)
				}
				if e = s.verifyExecutionPin(DatabaseExecutionPin{Generation: "older", ManifestSHA256: pin.ManifestSHA256}, time.Now()); e == nil {
					t.Fatal("wrong generation admitted")
				}
				otherPub, otherPriv, e := ed25519.GenerateKey(rand.Reader)
				if e != nil {
					t.Fatal(e)
				}
				otherPolicy := p
				otherPolicy.PublicKey = otherPub
				otherSig := ed25519.Sign(otherPriv, append([]byte(databaseManifestDomain), raw...))
				other, e := PrepareDatabaseSnapshot(ctx, dir, bytes.NewReader(input), raw, otherSig, otherPolicy)
				if e != nil {
					t.Fatal(e)
				}
				defer func() { _ = other.Close() }()
				if e = other.verifyExecutionPin(pin, time.Now()); e == nil {
					t.Fatal("independently signed replacement authority admitted")
				}
				if e = s.verifyExecutionPin(pin, m.ExpiresAt); e == nil {
					t.Fatal("expired snapshot admitted")
				}
				mutableRaw := bytes.Clone(raw)
				mutableKey := ed25519.PublicKey(bytes.Clone(pub))
				mutablePolicy := p
				mutablePolicy.PublicKey = mutableKey
				immutablePin := DatabaseExecutionPin{Generation: m.Generation, ManifestSHA256: DatabaseAuthorizationSHA256(raw, pub)}
				source := &mutatingDatabaseReader{Reader: bytes.NewReader(input), mutate: func() { copy(mutableKey, otherPub); mutableRaw[0] ^= 1 }}
				frozen, e := PrepareDatabaseSnapshot(ctx, dir, source, mutableRaw, sig, mutablePolicy)
				if e != nil {
					t.Fatal(e)
				}
				defer func() { _ = frozen.Close() }()
				if e = frozen.verifyExecutionPin(immutablePin, time.Now()); e != nil {
					t.Fatal("verified authorization changed during reader callback", e)
				}
				changed := DatabaseExecutionPin{Generation: m.Generation, ManifestSHA256: DatabaseAuthorizationSHA256(mutableRaw, mutableKey)}
				if e = frozen.verifyExecutionPin(changed, time.Now()); e == nil {
					t.Fatal("unverified replacement authorization accepted")
				}
				closeCtx, closeCancel := context.WithCancel(ctx)
				defer closeCancel()
				owned := &closingDatabaseStream{Reader: bytes.NewReader(input), close: closeCancel}
				closed, e := PrepareDatabaseSnapshotFromStream(closeCtx, dir, owned, raw, sig, p)
				if closed != nil {
					_ = closed.Close()
				}
				if !errors.Is(e, context.Canceled) {
					t.Fatalf("cancellation during owned source closure: %v", e)
				}
				closeErrCtx, closeErrCancel := context.WithCancel(ctx)
				defer closeErrCancel()
				closeFailure := errors.New("fixture close failed")
				ownedError := &closingDatabaseStream{Reader: bytes.NewReader(input), close: closeErrCancel, err: closeFailure}
				closed, e = PrepareDatabaseSnapshotFromStream(closeErrCtx, dir, ownedError, raw, sig, p)
				if closed != nil {
					_ = closed.Close()
					t.Fatal("canceled stream returned snapshot")
				}
				if !errors.Is(e, context.Canceled) || !errors.Is(e, closeFailure) {
					t.Fatalf("both cancellation and close failure must survive: %v", e)
				}
				buf := make([]byte, len(input))
				if _, e = s.ReadAt(buf, 0); e != nil || !bytes.Equal(buf, input) {
					t.Fatal("snapshot bytes mismatch", e)
				}
			}
			files, e := os.ReadDir(dir)
			if e != nil || len(files) != 0 {
				t.Fatal("staging file leaked", e)
			}
		})
	}
}

type mutatingDatabaseReader struct {
	io.Reader
	mutate func()
}

func (r *mutatingDatabaseReader) Read(b []byte) (int, error) {
	if r.mutate != nil {
		r.mutate()
		r.mutate = nil
	}
	return r.Reader.Read(b)
}

func TestOwnedDatabaseStreamCancellation(t *testing.T) {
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
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(b.Bytes())
	for _, mode := range []string{"blocked initial read", "blocked EOF probe", "signed expiry"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				now := time.Now().UTC()
				expiry := now.Add(time.Minute)
				if mode == "signed expiry" {
					expiry = now.Add(time.Second)
				}
				m := DatabaseSnapshotManifest{Version: 1, Source: "https://example.invalid/npm/all.zip", Generation: "fixture-stream", SHA256: hex.EncodeToString(h[:]), CompressedBytes: int64(b.Len()), ExpandedBytes: int64(len(body)), Records: 1, IssuedAt: now, ExpiresAt: expiry}
				raw, e := json.Marshal(m)
				if e != nil {
					t.Fatal(e)
				}
				sig := ed25519.Sign(priv, append([]byte(databaseManifestDomain), raw...))
				p := DatabaseSnapshotPolicy{Source: m.Source, PublicKey: pub, MaxCompressedBytes: 1 << 20, MaxExpandedBytes: 1 << 20, MaxRecords: 10, MaxAge: time.Hour}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				dir := t.TempDir()
				if e = os.Chmod(dir, 0700); e != nil {
					t.Fatal(e)
				}
				source := &blockingDatabaseStream{blocked: make(chan struct{}), released: make(chan struct{})}
				if mode == "blocked EOF probe" {
					source.data = bytes.NewReader(b.Bytes())
				}
				done := make(chan error, 1)
				go func() {
					s, e := PrepareDatabaseSnapshotFromStream(ctx, dir, source, raw, sig, p)
					if s != nil {
						_ = s.Close()
					}
					done <- e
				}()
				select {
				case <-source.blocked:
				case <-time.After(3 * time.Second):
					t.Fatal("targeted read not reached")
				}

				if mode != "signed expiry" {
					cancel()
				} else {
					synctest.Wait()
					time.Sleep(time.Until(expiry.Add(-time.Nanosecond)))
					synctest.Wait()
					select {
					case err := <-done:
						t.Fatalf("stream stopped before signed expiry: %v", err)
					default:
					}
				}
				select {
				case e = <-done:
					want := context.Canceled
					if mode == "signed expiry" {
						want = context.DeadlineExceeded
						if time.Now().Before(expiry) {
							t.Fatal("deadline completed before signed expiry")
						}
					}
					if !errors.Is(e, want) {
						t.Fatalf("want %v, got %v", want, e)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("owned stream failed to unblock")
				}
				entries, e := os.ReadDir(dir)
				if e != nil || len(entries) != 0 {
					t.Fatal("staging file leaked", e)
				}
				select {
				case <-source.released:
				default:
					t.Fatal("owned source not closed")
				}
			})
		})
	}
}

// The target read cannot complete until Close releases it. The EOF-probe
// fixture first delivers exactly all payload bytes, irrespective of read sizes.
type blockingDatabaseStream struct {
	data              *bytes.Reader
	blocked, released chan struct{}
}

func (r *blockingDatabaseStream) Read(b []byte) (int, error) {
	if r.data != nil && r.data.Len() > 0 {
		return r.data.Read(b)
	}
	close(r.blocked)
	<-r.released
	return 0, io.ErrClosedPipe
}
func (r *blockingDatabaseStream) Close() error { close(r.released); return nil }

type closingDatabaseStream struct {
	io.Reader
	close func()
	err   error
}

func (s *closingDatabaseStream) Close() error { s.close(); return s.err }
