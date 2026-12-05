//go:build linux

package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// No caller-selected trust path, environment override or fallback. Provisioning
// requires a privileged operator outside the agent's OS security boundary.
func readSourceControlFile(filename string, limit int64) ([]byte, error) {
	for _, name := range []string{"/", "/etc", filepath.Dir(sourceAuthorityPath)} {
		info, err := os.Lstat(name)
		if err != nil || !info.IsDir() || !rootControlled(info) {
			return nil, fmt.Errorf("trusted source authority directory unavailable or unsafe")
		}
	}
	f, err := openReceipt(filename)
	if err != nil {
		return nil, fmt.Errorf("trusted source control file unavailable")
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !rootControlled(info) || info.Size() > limit {
		return nil, fmt.Errorf("unsafe source control file")
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, fmt.Errorf("invalid source control file")
	}
	return raw, nil
}
func loadSourceAuthority() (ed25519.PublicKey, error) {
	raw, err := readSourceControlFile(sourceAuthorityPath, 65)
	if err != nil {
		return nil, err
	}
	encoded := strings.TrimSuffix(string(raw), "\n")
	key, err := hex.DecodeString(encoded)
	if err != nil || len(key) != ed25519.PublicKeySize || hex.EncodeToString(key) != encoded {
		return nil, fmt.Errorf("invalid source authority key")
	}
	return ed25519.PublicKey(key), nil
}
func checkSourceRevocation(auth sourceAuthorization) error {
	key, err := loadSourceAuthority()
	if err != nil {
		return err
	}
	raw, err := readSourceControlFile(sourceRevocationPath, maxRevocationBytes)
	if err != nil {
		return err
	}
	return verifySourceRevocation(raw, key, auth)
}
func rootControlled(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == 0 && info.Mode().Perm()&0022 == 0
}
