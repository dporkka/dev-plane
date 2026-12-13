package verifier

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"github.com/ai-dev-control-plane/repoprotocol"
)

const maxSecurityCacheEntry = 48 << 20

type SecurityCacheEntry struct {
	Receipt  repoprotocol.RemoteCIReceipt `json:"receipt"`
	Manifest []byte                       `json:"manifest"`
	Report   []byte                       `json:"report"`
}

// SecurityScanCache is a private, host-owned, single-controller file cache.
// Do not share the directory with untrusted workers or multiple writers. It
// does not authorize reuse for a different scheduler attempt. A host quota
// remains necessary for protection against other processes or filesystem races.
type SecurityScanCache struct {
	root       *os.Root
	maxBytes   int64
	maxEntries int
	mu         sync.Mutex
}

func OpenSecurityScanCache(dir string, maxBytes int64, maxEntries int) (*SecurityScanCache, error) {
	if maxBytes <= 0 || maxEntries <= 0 || maxEntries > 10000 {
		return nil, errors.New("invalid cache budget")
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, errors.New("cache requires a private 0700 host directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &SecurityScanCache{root: root, maxBytes: maxBytes, maxEntries: maxEntries}, nil
}
func (c *SecurityScanCache) Close() error { c.mu.Lock(); defer c.mu.Unlock(); return c.root.Close() }

func securityCacheFilename(p repoprotocol.SecurityScanPolicy) (string, error) {
	key, err := repoprotocol.SecurityScanCacheKey(p.Inputs)
	if err != nil {
		return "", err
	}
	if p.LeaseID == "" || p.WorkerID == "" || p.CI.PipelineID == "" || p.CI.RunID == "" || p.CI.JobID == "" || p.CI.AttemptID == "" {
		return "", errors.New("cache requires exact lease and attempt")
	}
	raw, err := json.Marshal(struct {
		Key, Lease, Worker string
		CI                 repoprotocol.RemoteCIPolicy
	}{key, p.LeaseID, p.WorkerID, p.CI})
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(append([]byte("dev-plane/security-cache-storage/v1\x00"), raw...))
	return hex.EncodeToString(hash[:]) + ".json", nil
}
func verifySecurityCacheEntry(e SecurityCacheEntry, p repoprotocol.SecurityScanPolicy, now time.Time) error {
	if len(e.Report) > 32<<20 {
		return errors.New("oversized cache report")
	}
	return repoprotocol.VerifyTenantSecurityScanEvidence(e.Receipt, e.Manifest, e.Report, p, now)
}
func (c *SecurityScanCache) Get(p repoprotocol.SecurityScanPolicy, now time.Time) (SecurityCacheEntry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.get(p, now)
}
func (c *SecurityScanCache) get(p repoprotocol.SecurityScanPolicy, now time.Time) (SecurityCacheEntry, error) {
	var entry SecurityCacheEntry
	name, err := securityCacheFilename(p)
	if err != nil {
		return entry, err
	}
	info, err := c.root.Lstat(name)
	if err != nil {
		return entry, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > maxSecurityCacheEntry || info.Size() > c.maxBytes {
		return entry, errors.New("invalid cache entry")
	}
	file, err := c.root.Open(name)
	if err != nil {
		return entry, err
	}
	defer func() { _ = file.Close() }()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return entry, errors.New("invalid opened cache entry")
	}
	limit := int64(maxSecurityCacheEntry)
	if c.maxBytes < limit {
		limit = c.maxBytes
	}
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return entry, errors.New("cache entry exceeds read limit")
	}
	if err = json.Unmarshal(raw, &entry); err != nil {
		return SecurityCacheEntry{}, err
	}
	if err = verifySecurityCacheEntry(entry, p, now); err != nil {
		return SecurityCacheEntry{}, err
	}
	return entry, nil
}
func (c *SecurityScanCache) Put(entry SecurityCacheEntry, p repoprotocol.SecurityScanPolicy, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	name, err := securityCacheFilename(p)
	if err != nil {
		return err
	}
	if err = verifySecurityCacheEntry(entry, p, now); err != nil {
		return err
	}
	if _, err = c.root.Lstat(name); err == nil {
		_, err = c.get(p, now)
		if err != nil {
			return err
		}
		dir, err := c.root.Open(".")
		if err != nil {
			return err
		}
		defer func() { _ = dir.Close() }()
		return dir.Sync()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if len(raw) > maxSecurityCacheEntry || int64(len(raw)) > c.maxBytes {
		return errors.New("cache entry exceeds budget")
	}
	dir, err := c.root.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.ReadDir(c.maxEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if len(entries) >= c.maxEntries {
		return errors.New("cache entry count budget exceeded")
	}
	used := int64(0)
	for _, existing := range entries {
		info, err := existing.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > c.maxBytes-used {
			return errors.New("cache storage budget exceeded or invalid file")
		}
		used += info.Size()
	}
	if int64(len(raw)) > c.maxBytes-used {
		return errors.New("cache byte budget exceeded")
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return err
	}
	tmp := ".pending-" + hex.EncodeToString(random[:])
	file, err := c.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = c.root.Remove(tmp) }()
	_, writeErr := file.Write(raw)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err = errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	// Publish without replacing existing evidence. All tmp files count toward
	// the budget; an interrupted writer can be reclaimed only by the owner.
	if err = c.root.Link(tmp, name); err != nil {
		return err
	}
	if err = c.root.Remove(tmp); err != nil {
		return err
	}
	return dir.Sync()
}
