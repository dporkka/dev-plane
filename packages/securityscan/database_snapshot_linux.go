//go:build linux

package securityscan

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"sync"
	"time"
)

const databaseManifestDomain = "dev-plane/npm-osv-database/v1\x00"

// DatabaseSnapshotManifest is a canonical, externally authenticated host
// admission record. A transport checksum alone is not a trusted signature.
// The issuer must independently establish database provenance and coverage.
type DatabaseSnapshotManifest struct {
	Version         int       `json:"version"`
	Source          string    `json:"source"`
	Generation      string    `json:"generation"`
	SHA256          string    `json:"sha256"`
	CompressedBytes int64     `json:"compressed_bytes"`
	ExpandedBytes   int64     `json:"expanded_bytes"`
	Records         int       `json:"records"`
	IssuedAt        time.Time `json:"issued_at"`
	ExpiresAt       time.Time `json:"expires_at"`
}
type DatabaseSnapshotPolicy struct {
	Source                               string
	PublicKey                            ed25519.PublicKey
	MaxCompressedBytes, MaxExpandedBytes int64
	MaxRecords                           int
	MaxAge                               time.Duration
}

// PreparedDatabaseSnapshot is a read-only, unlinked file descriptor; the
// caller owns Close. It has no path for an agent to replace. The staging
// directory and process must be under an exclusive trusted OS identity.
// This is a preparation API, not a scheduler or scanner admission API.
type PreparedDatabaseSnapshot struct {
	file                *os.File
	manifest            DatabaseSnapshotManifest
	authorizationSHA256 string
	authoritySHA256     string
}

func (s *PreparedDatabaseSnapshot) ReadAt(p []byte, off int64) (int, error) {
	return s.file.ReadAt(p, off)
}
func (s *PreparedDatabaseSnapshot) Close() error                       { return s.file.Close() }
func (s *PreparedDatabaseSnapshot) Manifest() DatabaseSnapshotManifest { return s.manifest }

// DatabaseExecutionPin must come from the trusted scheduler's current
// generation and authorization policy, never from the prepared handle itself.
// Exact pinning prevents substitution of an older generation for this run;
// durable monotonic generation selection is a separate controller obligation.
type DatabaseExecutionPin struct{ Generation, ManifestSHA256 string }

func (s *PreparedDatabaseSnapshot) verifyExecutionPin(pin DatabaseExecutionPin, now time.Time) error {
	if s == nil || s.file == nil || !validSHA256(pin.ManifestSHA256) || pin.ManifestSHA256 != s.authorizationSHA256 || pin.Generation != s.manifest.Generation || now.Before(s.manifest.IssuedAt) || !now.Before(s.manifest.ExpiresAt) {
		return errors.New("database execution authorization mismatch or expired")
	}
	return nil
}

// DatabaseAuthorizationSHA256 binds the canonical manifest to the trusted
// authority's exact public key. This helper does not verify a signature.
func DatabaseAuthorizationSHA256(raw []byte, key ed25519.PublicKey) string {
	h := sha256.New()
	_, _ = h.Write([]byte("dev-plane/database-execution-authorization/v1\x00"))
	_, _ = h.Write(key)
	_, _ = h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}

type snapshotContextReader struct {
	ctx    context.Context
	source io.Reader
}

func (r snapshotContextReader) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	n, e := r.source.Read(p)
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return n, e
}
func snapshotFresh(m DatabaseSnapshotManifest, p DatabaseSnapshotPolicy, now time.Time) bool {
	return !m.IssuedAt.IsZero() && !m.IssuedAt.After(now) && m.ExpiresAt.After(now) && m.ExpiresAt.After(m.IssuedAt) && now.Sub(m.IssuedAt) <= p.MaxAge && m.ExpiresAt.Sub(m.IssuedAt) <= p.MaxAge
}

// PrepareDatabaseSnapshot verifies a pinned host-authority signature before
// consuming bytes. It streams at most the signed size to an
// owner-private temporary file and separately probes for EOF. It validates every ZIP member with explicit
// bounds, and returns only a read-only anonymous descriptor. The caller must
// reserve disk/memory externally and provide a deadline-aware source Reader;
// cancellation cannot interrupt an arbitrary blocked Reader.Read call.
func PrepareDatabaseSnapshot(ctx context.Context, dir string, source io.Reader, raw, signature []byte, p DatabaseSnapshotPolicy) (*PreparedDatabaseSnapshot, error) {
	return prepareDatabaseSnapshot(ctx, dir, source, raw, signature, p, nil)
}

// PrepareDatabaseSnapshotFromStream owns source from entry through return.
// The trusted source must implement Close that is safe concurrently with Read,
// promptly interrupts blocked reads and returns promptly itself (e.g. os.Pipe
// or an appropriate HTTP response body). This contract is not guaranteed by
// arbitrary io.ReadCloser implementations. No reader goroutine is abandoned.
func PrepareDatabaseSnapshotFromStream(ctx context.Context, dir string, source io.ReadCloser, raw, signature []byte, p DatabaseSnapshotPolicy) (*PreparedDatabaseSnapshot, error) {
	if source == nil {
		return nil, errors.New("missing owned database stream")
	}
	closeSource := sync.OnceValue(source.Close)
	result, err := prepareDatabaseSnapshot(ctx, dir, source, raw, signature, p, closeSource)
	err = errors.Join(err, closeSource(), ctx.Err())
	if result != nil && !snapshotFresh(result.manifest, p, time.Now()) {
		err = errors.Join(err, errors.New("database snapshot expired during source closure"))
	}
	if err != nil {
		if result != nil {
			err = errors.Join(err, result.Close())
		}
		return nil, err
	}
	return result, nil
}
func prepareDatabaseSnapshot(ctx context.Context, dir string, source io.Reader, raw, signature []byte, p DatabaseSnapshotPolicy, closeSource func() error) (*PreparedDatabaseSnapshot, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if source == nil || len(raw) == 0 || len(raw) > 8192 || len(signature) != ed25519.SignatureSize || len(p.PublicKey) != ed25519.PublicKeySize || p.MaxCompressedBytes <= 0 || p.MaxCompressedBytes > 512<<20 || p.MaxExpandedBytes <= 0 || p.MaxExpandedBytes > 2<<30 || p.MaxRecords <= 0 || p.MaxRecords > 500000 || p.MaxAge <= 0 || p.MaxAge > 7*24*time.Hour {
		return nil, errors.New("invalid database snapshot policy")
	}
	// Freeze caller-owned authorization material before invoking any reader.
	raw = bytes.Clone(raw)
	signature = bytes.Clone(signature)
	p.PublicKey = ed25519.PublicKey(bytes.Clone(p.PublicKey))
	if !ed25519.Verify(p.PublicKey, append([]byte(databaseManifestDomain), raw...), signature) {
		return nil, errors.New("database snapshot signature mismatch")
	}
	authorization := DatabaseAuthorizationSHA256(raw, p.PublicKey)
	authority := sha256.Sum256(p.PublicKey)
	var m DatabaseSnapshotManifest
	if e := json.Unmarshal(raw, &m); e != nil {
		return nil, e
	}
	canonical, e := json.Marshal(m)
	if e != nil || !bytes.Equal(canonical, raw) {
		return nil, errors.New("noncanonical database manifest")
	}
	u, e := url.Parse(m.Source)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || m.Version != 1 || m.Source != p.Source || !validOSVIdentity(m.Generation) || !validSHA256(m.SHA256) || m.CompressedBytes <= 0 || m.CompressedBytes > p.MaxCompressedBytes || m.ExpandedBytes <= 0 || m.ExpandedBytes > p.MaxExpandedBytes || m.Records <= 0 || m.Records > p.MaxRecords || !snapshotFresh(m, p, time.Now()) {
		return nil, errors.New("database manifest outside trusted policy")
	}
	ctx, cancel := context.WithDeadline(ctx, m.ExpiresAt)
	defer cancel()
	if closeSource != nil {
		stop := context.AfterFunc(ctx, func() { _ = closeSource() })
		defer stop()
	}
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, errors.New("database staging requires private directory")
	}
	f, e := os.CreateTemp(dir, ".osv-snapshot-")
	if e != nil {
		return nil, e
	}
	name := f.Name()
	defer func() {
		if f != nil {
			_ = f.Close()
		}
		if name != "" {
			_ = os.Remove(name)
		}
	}()
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, hash), io.LimitReader(snapshotContextReader{ctx, source}, m.CompressedBytes))
	if e != nil {
		return nil, e
	}
	if n != m.CompressedBytes {
		return nil, errors.New("database snapshot length mismatch")
	}
	var extra [1]byte
	if _, probeErr := io.ReadFull(snapshotContextReader{ctx, source}, extra[:]); probeErr != io.EOF {
		if probeErr != nil {
			return nil, probeErr
		}
		return nil, errors.New("database exceeds signed byte reservation")
	}
	if n != m.CompressedBytes || hex.EncodeToString(hash.Sum(nil)) != m.SHA256 {
		return nil, errors.New("database snapshot length or digest mismatch")
	}
	if e = f.Chmod(0400); e != nil {
		return nil, e
	}
	readOnly, e := os.Open(name)
	if e != nil {
		return nil, e
	}
	success := false
	defer func() {
		if !success {
			_ = readOnly.Close()
		}
	}()
	original, e := f.Stat()
	if e != nil {
		return nil, e
	}
	opened, e := readOnly.Stat()
	if e != nil || !os.SameFile(original, opened) || !opened.Mode().IsRegular() || opened.Size() != n {
		return nil, errors.New("database staging identity changed")
	}
	if e = os.Remove(name); e != nil {
		return nil, e
	}
	name = ""
	e = f.Close()
	f = nil
	if e != nil {
		return nil, e
	}
	// Rehash the descriptor used for all subsequent validation, not a path.
	hash.Reset()
	n, e = io.Copy(hash, snapshotContextReader{ctx, io.NewSectionReader(readOnly, 0, m.CompressedBytes+1)})
	if e != nil {
		return nil, e
	}
	if n != m.CompressedBytes || hex.EncodeToString(hash.Sum(nil)) != m.SHA256 {
		return nil, errors.New("staged database digest mismatch")
	}
	records, expanded, e := validateOSVArchive(ctx, readOnly, m.CompressedBytes, m.Records, uint64(m.ExpandedBytes))
	if e != nil {
		return nil, e
	}
	if records != m.Records || expanded != uint64(m.ExpandedBytes) {
		return nil, errors.New("database snapshot coverage count mismatch")
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if !snapshotFresh(m, p, time.Now()) {
		return nil, errors.New("database snapshot expired during preparation")
	}
	success = true
	return &PreparedDatabaseSnapshot{file: readOnly, manifest: m, authorizationSHA256: authorization, authoritySHA256: hex.EncodeToString(authority[:])}, nil
}
