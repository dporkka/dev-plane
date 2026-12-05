//go:build linux

package securityscan

import (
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
	"strconv"
	"syscall"
	"time"
)

// DatabaseGenerationPolicy belongs to the trusted controller, not an agent.
// A ledger is scoped to one HTTPS source and one already trusted authority.
// Only canonical, positive numeric generations are supported (e.g. GCS).
// This is not publisher provenance, signer provisioning or scheduler fencing.
type DatabaseGenerationPolicy struct {
	Source            string
	AuthorityKey      ed25519.PublicKey
	MinimumGeneration uint64
}

type databaseGenerationState struct {
	Version             int    `json:"version"`
	Source              string `json:"source"`
	AuthoritySHA256     string `json:"authority_sha256"`
	Generation          uint64 `json:"generation"`
	AuthorizationSHA256 string `json:"authorization_sha256"`
	DatabaseSHA256      string `json:"database_sha256"`
}

// InitializeDatabaseGeneration explicitly seeds a new owner-private ledger
// from an independently selected, verified prepared snapshot. Exact retries
// reconcile an already committed identical record. Do not call
// this to recover a missing ledger. Provisioning and backup rollback defense
// require a separate trusted administrative process.
func InitializeDatabaseGeneration(ctx context.Context, dir string, s *PreparedDatabaseSnapshot, pin DatabaseExecutionPin, p DatabaseGenerationPolicy) error {
	return recordDatabaseGeneration(ctx, dir, s, pin, p, true)
}

// AdvanceDatabaseGeneration reopens the ledger under an interprocess lock.
// Exact retries are idempotent; older generations, same-generation conflicts,
// lost/corrupt state and authority changes fail closed. It is a local
// high-water record, not a lease, execution pin issuer or permission to run.
// The caller must durably provision the directory (including its parent
// directory entry) on local storage, preserve it, prevent
// untrusted writes/restores, and fence actual execution/publication separately.
func AdvanceDatabaseGeneration(ctx context.Context, dir string, s *PreparedDatabaseSnapshot, pin DatabaseExecutionPin, p DatabaseGenerationPolicy) error {
	return recordDatabaseGeneration(ctx, dir, s, pin, p, false)
}

func privateLedgerFile(info os.FileInfo, mode os.FileMode, regular bool) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Uid == uint32(os.Geteuid()) && info.Mode().Perm() == mode && (!regular || (info.Mode().IsRegular() && st.Nlink == 1))
}

func recordDatabaseGeneration(ctx context.Context, dir string, s *PreparedDatabaseSnapshot, pin DatabaseExecutionPin, p DatabaseGenerationPolicy, initialize bool) error {
	return recordDatabaseGenerationWithSync(ctx, dir, s, pin, p, initialize, syncGenerationDirectory)
}

// The sync function permits deterministic filesystem-boundary fault tests.
func recordDatabaseGenerationWithSync(ctx context.Context, dir string, s *PreparedDatabaseSnapshot, pin DatabaseExecutionPin, p DatabaseGenerationPolicy, initialize bool, syncDir func(*os.Root) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(p.AuthorityKey) != ed25519.PublicKeySize || p.MinimumGeneration == 0 || p.Source == "" {
		return errors.New("invalid trusted generation policy")
	}
	if err := s.verifyExecutionPin(pin, time.Now()); err != nil {
		return err
	}
	keyHash := sha256.Sum256(p.AuthorityKey)
	authority := hex.EncodeToString(keyHash[:])
	generation, err := strconv.ParseUint(s.manifest.Generation, 10, 64)
	if err != nil || generation == 0 || strconv.FormatUint(generation, 10) != s.manifest.Generation || generation < p.MinimumGeneration || s.manifest.Source != p.Source || s.authoritySHA256 != authority || !validSHA256(s.manifest.SHA256) {
		return errors.New("database generation outside trusted policy")
	}
	next := databaseGenerationState{Version: 1, Source: p.Source, AuthoritySHA256: authority, Generation: generation, AuthorizationSHA256: pin.ManifestSHA256, DatabaseSHA256: s.manifest.SHA256}
	ctx, cancel := context.WithDeadline(ctx, s.manifest.ExpiresAt)
	defer cancel()
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || !privateLedgerFile(info, 0700, false) {
		return errors.New("generation ledger requires private owner directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) || !privateLedgerFile(opened, 0700, false) {
		return errors.New("generation ledger directory changed")
	}
	// O_NOFOLLOW and O_NONBLOCK reject symlinks and avoid blocking on FIFOs.
	lock, err := root.OpenFile("ledger.lock", os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	li, err := lock.Stat()
	if err != nil || !privateLedgerFile(li, 0600, true) {
		return errors.New("invalid generation ledger lock")
	}
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
			return err
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()
	if err = s.verifyExecutionPin(pin, time.Now()); err != nil {
		return err
	}
	current, err := root.OpenFile("current.json", os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	switch {
	case err == nil:
		ci, e := current.Stat()
		if e != nil || !privateLedgerFile(ci, 0600, true) || ci.Size() > 8192 {
			_ = current.Close()
			return errors.New("invalid generation ledger state")
		}
		raw, e := io.ReadAll(io.LimitReader(current, 8193))
		closeErr := current.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
		var old databaseGenerationState
		if len(raw) > 8192 || json.Unmarshal(raw, &old) != nil {
			return errors.New("invalid generation ledger record")
		}
		canon, e := json.Marshal(old)
		if e != nil || !bytes.Equal(canon, raw) || old.Version != 1 || old.Source != p.Source || old.AuthoritySHA256 != authority || old.Generation == 0 || !validSHA256(old.AuthorizationSHA256) || !validSHA256(old.DatabaseSHA256) {
			return errors.New("invalid or mismatched generation ledger record")
		}
		if initialize && old != next {
			return errors.New("generation ledger already initialized with different authorization")
		}
		if generation < old.Generation {
			return errors.New("database generation rollback rejected")
		}
		if generation == old.Generation {
			if old != next {
				return errors.New("conflicting database generation authorization")
			}
			if err = syncDir(root); err != nil {
				return err
			}
			if err = ctx.Err(); err != nil {
				return err
			}
			return s.verifyExecutionPin(pin, time.Now())
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	case !initialize:
		return errors.New("generation ledger missing; explicit bootstrap required")
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	nonce := make([]byte, 16)
	if _, err = rand.Read(nonce); err != nil {
		return err
	}
	pending := ".pending-" + hex.EncodeToString(nonce)
	f, err := root.OpenFile(pending, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer func() {
		if f != nil {
			_ = f.Close()
		}
		if pending != "" {
			_ = root.Remove(pending)
		}
	}()
	if _, err = f.Write(raw); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	err = f.Close()
	f = nil
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = s.verifyExecutionPin(pin, time.Now()); err != nil {
		return err
	}
	if initialize {
		if err = root.Link(pending, "current.json"); err != nil {
			return err
		}
		if err = root.Remove(pending); err != nil {
			return err
		}
	} else {
		if err = root.Rename(pending, "current.json"); err != nil {
			return err
		}
	}
	pending = ""
	if err = syncDir(root); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return s.verifyExecutionPin(pin, time.Now())
}

func syncGenerationDirectory(root *os.Root) error {
	d, e := root.Open(".")
	if e != nil {
		return e
	}
	return errors.Join(d.Sync(), d.Close())
}
