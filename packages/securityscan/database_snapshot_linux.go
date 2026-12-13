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
	"strings"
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
	file     *os.File
	manifest DatabaseSnapshotManifest
}

func (s *PreparedDatabaseSnapshot) ReadAt(p []byte, off int64) (int, error) {
	return s.file.ReadAt(p, off)
}
func (s *PreparedDatabaseSnapshot) Close() error                       { return s.file.Close() }
func (s *PreparedDatabaseSnapshot) Manifest() DatabaseSnapshotManifest { return s.manifest }

type snapshotContextReader struct {
	ctx    context.Context
	source io.Reader
}

func (r snapshotContextReader) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.source.Read(p)
}
func snapshotFresh(m DatabaseSnapshotManifest, p DatabaseSnapshotPolicy, now time.Time) bool {
	return !m.IssuedAt.IsZero() && !m.IssuedAt.After(now) && m.ExpiresAt.After(now) && m.ExpiresAt.After(m.IssuedAt) && now.Sub(m.IssuedAt) <= p.MaxAge && m.ExpiresAt.Sub(m.IssuedAt) <= p.MaxAge
}

// PrepareDatabaseSnapshot verifies a pinned host-authority signature before
// consuming bytes. It streams at most the signed size plus one byte to an
// owner-private temporary file, validates every ZIP member with explicit
// bounds, and returns only a read-only anonymous descriptor. The caller must
// reserve disk/memory externally and provide a deadline-aware source Reader;
// cancellation cannot interrupt an arbitrary blocked Reader.Read call.
func PrepareDatabaseSnapshot(ctx context.Context, dir string, source io.Reader, raw, signature []byte, p DatabaseSnapshotPolicy) (*PreparedDatabaseSnapshot, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if source == nil || len(raw) == 0 || len(raw) > 8192 || len(signature) != ed25519.SignatureSize || len(p.PublicKey) != ed25519.PublicKeySize || p.MaxCompressedBytes <= 0 || p.MaxCompressedBytes > 512<<20 || p.MaxExpandedBytes <= 0 || p.MaxExpandedBytes > 2<<30 || p.MaxRecords <= 0 || p.MaxRecords > 500000 || p.MaxAge <= 0 || p.MaxAge > 7*24*time.Hour {
		return nil, errors.New("invalid database snapshot policy")
	}
	if !ed25519.Verify(p.PublicKey, append([]byte(databaseManifestDomain), raw...), signature) {
		return nil, errors.New("database snapshot signature mismatch")
	}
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
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, errors.New("database staging requires private directory")
	}
	f, e := os.CreateTemp(dir, ".osv-snapshot-")
	if e != nil {
		return nil, e
	}
	name := f.Name()
	defer func() { _ = f.Close(); _ = os.Remove(name) }()
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, hash), io.LimitReader(snapshotContextReader{ctx, source}, m.CompressedBytes+1))
	if e != nil {
		return nil, e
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
	if e = f.Close(); e != nil {
		return nil, e
	}
	// Rehash the descriptor used for all subsequent validation, not a path.
	hash.Reset()
	n, e = io.Copy(hash, snapshotContextReader{ctx, io.NewSectionReader(readOnly, 0, m.CompressedBytes+1)})
	if e != nil || n != m.CompressedBytes || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), m.SHA256) {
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
	return &PreparedDatabaseSnapshot{readOnly, m}, nil
}
