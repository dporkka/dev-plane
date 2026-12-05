package buildrecipe

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// StoreCheckpoint stores immutable, content-addressed metadata in a trusted,
// private local directory. The hard link publishes atomically without overwrite.
// This is not a fenced execution receipt, artifact store or authorization grant.
func StoreCheckpoint(root *os.Root, c Checkpoint) error {
	id, err := c.Digest()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	tmp := ".checkpoint-" + hex.EncodeToString(nonce[:])
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	// Cleanup is best effort; the final name is published by an immutable hard link.
	defer func() { _ = root.Remove(tmp) }()
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := root.Link(tmp, id+".json"); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		old, err := LoadCheckpoint(root, id)
		if err != nil {
			return err
		}
		if old != c {
			return fmt.Errorf("checkpoint conflict")
		}
	}
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func LoadCheckpoint(root *os.Root, id string) (Checkpoint, error) {
	var c Checkpoint
	if !digest.MatchString(id) {
		return c, fmt.Errorf("invalid checkpoint digest")
	}
	f, err := root.Open(id + ".json")
	if err != nil {
		return c, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return c, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return c, fmt.Errorf("invalid checkpoint file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return c, err
	}
	if len(raw) > 4096 {
		return c, fmt.Errorf("checkpoint too large")
	}
	if _, err := exactObject(raw, "recipe_sha256", "phase", "package", "input_sha256", "output_sha256"); err != nil {
		return c, err
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return c, err
	}
	actual, err := c.Digest()
	if err != nil || actual != id {
		return Checkpoint{}, fmt.Errorf("checkpoint digest mismatch")
	}
	canonical, err := json.Marshal(c)
	if err != nil || !bytes.Equal(raw, canonical) {
		return Checkpoint{}, fmt.Errorf("noncanonical checkpoint")
	}
	return c, nil
}
