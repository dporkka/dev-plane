// Package outputview provides optional post-execution presentation. It does
// not execute original commands, determine success, or authorize evidence.
package outputview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"
)

const maxRawBytes = 8 << 20
const maxEncodedBytes = 12 << 20

type Result struct {
	Stdout   []byte `json:"stdout"`
	Stderr   []byte `json:"stderr"`
	ExitCode int    `json:"exit_code"`
}
type Policy struct {
	Enabled  bool
	MinBytes int
	Profile  string
}
type View struct {
	Result
	RawSHA256 string
	Compacted bool
}
type Filter func(context.Context, string, []byte) ([]byte, error)

var digestPattern = regexp.MustCompile("^[0-9a-f]{64}$")

func supported(profile string) bool {
	switch profile {
	case "pytest", "cargo-test", "vitest":
		return true
	}
	return false
}
func digest(data []byte) string { h := sha256.Sum256(data); return hex.EncodeToString(h[:]) }
func privateRoot(root string) error {
	st, e := os.Lstat(root)
	if e != nil {
		return e
	}
	if !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("capture root must be a private directory")
	}
	return nil
}

// ReadCapture verifies content-addressed custody before returning native data.
// The root must be operator-owned and inaccessible to untrusted writers.
func ReadCapture(root, sha string) (Result, error) {
	var r Result
	if !digestPattern.MatchString(sha) {
		return r, fmt.Errorf("invalid capture digest")
	}
	if e := privateRoot(root); e != nil {
		return r, e
	}
	path := filepath.Join(root, sha+".json")
	st, e := os.Lstat(path)
	if e != nil {
		return r, e
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > maxEncodedBytes {
		return r, fmt.Errorf("invalid capture file")
	}
	f, e := os.Open(path)
	if e != nil {
		return r, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, maxEncodedBytes+1))
	if e != nil {
		return r, e
	}
	if len(data) > maxEncodedBytes || digest(data) != sha {
		return r, fmt.Errorf("capture digest mismatch")
	}
	if e = json.Unmarshal(data, &r); e != nil {
		return Result{}, e
	}
	if len(r.Stdout) > maxRawBytes || len(r.Stderr) > maxRawBytes-len(r.Stdout) {
		return Result{}, fmt.Errorf("capture too large")
	}
	return r, nil
}

// capture publishes a complete content-addressed file without replacing any
// existing file. Digest verification detects accidental or unauthorized edits;
// this is not WORM storage or a substitute for canonical evidence authority.
func capture(root string, r Result) (string, error) {
	if e := privateRoot(root); e != nil {
		return "", e
	}
	if len(r.Stdout) > maxRawBytes || len(r.Stderr) > maxRawBytes-len(r.Stdout) {
		return "", fmt.Errorf("capture too large")
	}
	data, e := json.Marshal(r)
	if e != nil {
		return "", e
	}
	sha := digest(data)
	dest := filepath.Join(root, sha+".json")
	f, e := os.CreateTemp(root, ".capture-")
	if e != nil {
		return "", e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	defer f.Close()
	if _, e = f.Write(data); e != nil {
		return "", e
	}
	if e = f.Chmod(0400); e != nil {
		return "", e
	}
	if e = f.Sync(); e != nil {
		return "", e
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	if e = os.Link(tmp, dest); e != nil && !os.IsExist(e) {
		return "", e
	}
	if _, e = ReadCapture(root, sha); e != nil {
		return "", e
	}
	dir, e := os.Open(root)
	if e != nil {
		return "", e
	}
	defer dir.Close()
	if e = dir.Sync(); e != nil {
		return "", e
	}
	return sha, nil
}

// Present commits native output before any filtering. Only explicitly enabled,
// large successful stdout without stderr is eligible. Native failures, warnings,
// and filter errors retain the raw view. The exit code is never filtered.
func Present(ctx context.Context, root string, raw Result, p Policy, filter Filter) (View, error) {
	if e := ctx.Err(); e != nil {
		return View{}, e
	}
	if len(raw.Stdout) > maxRawBytes || len(raw.Stderr) > maxRawBytes-len(raw.Stdout) {
		return View{}, fmt.Errorf("capture too large")
	}
	raw.Stdout = bytes.Clone(raw.Stdout)
	raw.Stderr = bytes.Clone(raw.Stderr)
	sha, e := capture(root, raw)
	if e != nil {
		return View{}, e
	}
	view := View{Result: raw, RawSHA256: sha}
	if !p.Enabled || p.MinBytes <= 0 || len(raw.Stdout) < p.MinBytes || raw.ExitCode != 0 || len(raw.Stderr) > 0 || !supported(p.Profile) || filter == nil {
		return view, nil
	}
	compact, e := filter(ctx, p.Profile, bytes.Clone(raw.Stdout))
	if e != nil || ctx.Err() != nil || len(compact) == 0 || len(compact) >= len(raw.Stdout) {
		return view, nil
	}
	view.Stdout = bytes.Clone(compact)
	view.Compacted = true
	return view, nil
}

type boundedBuffer struct{ bytes.Buffer }

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if len(p) > maxRawBytes-b.Len() {
		return 0, fmt.Errorf("filter output too large")
	}
	return b.Buffer.Write(p)
}

// RTKFilter accepts only an operator-selected absolute executable and fixed
// pipe filters. Original argv never enters RTK or a shell. The operator must
// separately admit the executable and run it within the trusted egress policy.
func RTKFilter(path string) Filter {
	return func(ctx context.Context, profile string, input []byte) ([]byte, error) {
		if !filepath.IsAbs(path) || !supported(profile) || len(input) > maxRawBytes {
			return nil, fmt.Errorf("invalid filter configuration")
		}
		dir, e := os.MkdirTemp("", "devplane-outputview-")
		if e != nil {
			return nil, e
		}
		defer os.RemoveAll(dir)
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, path, "pipe", "-f", profile)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "XDG_CACHE_HOME=" + dir, "NO_COLOR=1"}
		cmd.Stdin = bytes.NewReader(input)
		var stdout, stderr boundedBuffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if e = cmd.Run(); e != nil {
			return nil, e
		}
		if stderr.Len() != 0 {
			return nil, fmt.Errorf("filter emitted diagnostics")
		}
		return bytes.Clone(stdout.Bytes()), nil
	}
}
