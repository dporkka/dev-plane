package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
)

// Limit each operator-selected evidence object. These are byte identity checks,
// not a guarantee that an archive contains the complete dependency closure.
const maxEnvironmentEvidenceBytes int64 = 64 << 20

func writeEnvironmentContents(manifest io.Reader, out io.Writer, args []string) error {
	recipe, err := openReceipt(args[0])
	if err != nil {
		return err
	}
	defer func() { _ = recipe.Close() }()
	lock, err := lockEnvironment(manifest, recipe, args[1])
	if err != nil {
		return err
	}
	pins := []string{lock.SourceSHA256, lock.ToolchainSHA256, lock.DependenciesSHA256, lock.PolicySHA256}
	names := []string{"source", "toolchain", "dependencies", "policy"}
	for i, path := range args[2:] {
		// Reuse existing regular-file descriptor checks with an explicit evidence cap.
		f, err := openBoundedRegularFile(path, maxEnvironmentEvidenceBytes)
		if err != nil {
			return fmt.Errorf("%s evidence: %w", names[i], err)
		}
		h := sha256.New()
		n, err := io.Copy(h, io.LimitReader(f, maxEnvironmentEvidenceBytes+1))
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if n > maxEnvironmentEvidenceBytes || hex.EncodeToString(h.Sum(nil)) != pins[i] {
			return fmt.Errorf("%s evidence digest mismatch", names[i])
		}
	}
	lock.Mode = "advisory-content-verified"
	return json.NewEncoder(out).Encode(struct {
		EnvironmentLock
		ContentDigestsVerified bool `json:"content_digests_verified"`
	}{EnvironmentLock: lock, ContentDigestsVerified: true})
}
