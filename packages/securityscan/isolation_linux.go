//go:build linux

package securityscan

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const maxSnapshotBytes = 64 << 20
const maxScannerBinary = 128 << 20
const maxSnapshotFiles = 10000

type SnapshotFile struct {
	Path string
	Data []byte
}

// SnapshotSHA256 binds the exact regular file paths and bytes using length
// prefixes. Only a trusted host may supply the expected snapshot identity.
func SnapshotSHA256(files []SnapshotFile) (string, error) {
	if len(files) == 0 || len(files) > maxSnapshotFiles {
		return "", errors.New("invalid snapshot file count")
	}
	ordered := append([]SnapshotFile(nil), files...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Path < ordered[j].Path })
	h := sha256.New()
	_, _ = io.WriteString(h, "dev-plane/security-snapshot/v1\x00")
	seen := map[string]bool{}
	total := 0
	for _, f := range ordered {
		if len(f.Path) > 4096 || f.Path == "" || path.IsAbs(f.Path) || path.Clean(f.Path) != f.Path || strings.ContainsAny(f.Path, "\\:\x00\r\n") {
			return "", errors.New("invalid snapshot path")
		}
		for _, part := range strings.Split(f.Path, "/") {
			if part == "." || part == ".." || part == ".git" {
				return "", errors.New("forbidden snapshot path")
			}
		}
		if seen[f.Path] {
			return "", errors.New("duplicate snapshot path")
		}
		seen[f.Path] = true
		for parent := path.Dir(f.Path); parent != "."; parent = path.Dir(parent) {
			if seen[parent] {
				return "", errors.New("snapshot file/directory collision")
			}
		}
		if len(f.Data) > maxSnapshotBytes-total {
			return "", errors.New("snapshot exceeds byte limit")
		}
		total += len(f.Data)
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(f.Path)))
		_, _ = h.Write(size[:])
		_, _ = io.WriteString(h, f.Path)
		binary.BigEndian.PutUint64(size[:], uint64(len(f.Data)))
		_, _ = h.Write(size[:])
		_, _ = h.Write(f.Data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// isolatedScannerPolicy is supplied by the trusted host, never deserialized
// from an agent request. Admitted means an operator has separately qualified
// provenance, licensing, exact executable bytes and fixed scanner arguments.
// This primitive supports static scanners only; no host /usr, home or sockets.
// It does not itself authorize callers or implement resource leases/cgroups.
type isolatedScannerPolicy struct {
	ExecutablePath       string
	ExecutableSHA256     string
	SnapshotSHA256       string
	Args                 []string
	Timeout              time.Duration
	Admitted             bool
	OSVNPMDatabase       []byte
	OSVNPMDatabaseSHA256 string
	AllowOSVNPMFindings  bool
	PreparedOSVDatabase  *PreparedDatabaseSnapshot
	PreparedOSVPin       DatabaseExecutionPin
}
type IsolatedScannerResult struct {
	Report           []byte
	ExitCode         int
	ExecutableSHA256 string
	SnapshotSHA256   string
	PolicySHA256     string
	DatabaseSHA256   string
}

func runIsolatedScanner(ctx context.Context, p isolatedScannerPolicy, files []SnapshotFile) (result *IsolatedScannerResult, scanErr error) {
	if !p.Admitted || !filepath.IsAbs(p.ExecutablePath) || p.Timeout <= 0 || p.Timeout > 10*time.Minute {
		return nil, errors.New("scanner not admitted or invalid execution policy")
	}
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(files) > maxSnapshotFiles {
		return nil, errors.New("snapshot exceeds file limit")
	}
	// Copy bytes before hashing and mounting; no workspace symlinks or mutable
	// source paths are ever exposed to the scanner.
	snapshot := make([]SnapshotFile, 0, len(files))
	total := 0
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(f.Data) > maxSnapshotBytes-total {
			return nil, errors.New("snapshot exceeds byte limit")
		}
		total += len(f.Data)
		snapshot = append(snapshot, SnapshotFile{Path: f.Path, Data: append([]byte(nil), f.Data...)})
	}
	digest, err := SnapshotSHA256(snapshot)
	if err != nil {
		return nil, err
	}
	if digest != p.SnapshotSHA256 {
		return nil, errors.New("snapshot digest mismatch")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Lstat(p.ExecutablePath)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("scanner executable must be a regular file")
	}
	bin, err := os.OpenFile(p.ExecutablePath, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = bin.Close() }()
	st, err := bin.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxScannerBinary || st.Mode().Perm()&0022 != 0 {
		return nil, errors.New("unsafe scanner executable")
	}
	payload, err := io.ReadAll(io.LimitReader(scannerContextReader{ctx: ctx, reader: bin}, maxScannerBinary+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(payload) > maxScannerBinary {
		return nil, errors.New("scanner executable exceeds limit or unreadable")
	}
	sum := sha256.Sum256(payload)
	exeDigest := hex.EncodeToString(sum[:])
	if exeDigest != p.ExecutableSHA256 {
		return nil, errors.New("scanner executable digest mismatch")
	}
	if err := validateStaticScanner(payload); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "devplane-isolated-scan-*")
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			result = nil
			scanErr = fmt.Errorf("remove scanner snapshot: %w", err)
		}
	}()
	input := filepath.Join(dir, "input")
	if err = os.Mkdir(input, 0700); err != nil {
		return nil, err
	}
	for _, f := range snapshot {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dst := filepath.Join(input, filepath.FromSlash(f.Path))
		if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return nil, err
		}
		if err = os.WriteFile(dst, f.Data, 0400); err != nil {
			return nil, err
		}
	}
	exe := filepath.Join(dir, "executable")
	if err = os.WriteFile(exe, payload, 0500); err != nil {
		return nil, err
	}
	name := filepath.Base(p.ExecutablePath)
	if name == "." || name == "/" || strings.ContainsAny(name, "\\:\x00\r\n") {
		return nil, errors.New("invalid scanner name")
	}
	inside := "/tool/" + name
	args := []string{"--unshare-all", "--unshare-user", "--disable-userns", "--die-with-parent", "--new-session", "--cap-drop", "ALL", "--clearenv", "--setenv", "HOME", "/tmp", "--setenv", "TMPDIR", "/tmp", "--setenv", "LANG", "C", "--proc", "/proc", "--dev", "/dev", "--size", "67108864", "--tmpfs", "/tmp", "--dir", "/tool", "--ro-bind", exe, inside, "--ro-bind", input, "/input", "--chdir", "/input", "--remount-ro", "/", "--", inside}
	databaseDigest := ""
	if p.OSVNPMDatabaseSHA256 != "" || len(p.OSVNPMDatabase) != 0 || p.PreparedOSVDatabase != nil {
		if !p.AllowOSVNPMFindings || !validSHA256(p.OSVNPMDatabaseSHA256) {
			return nil, errors.New("invalid OSV database policy")
		}
		dbdir := filepath.Join(dir, "database")
		dbfile := filepath.Join(dbdir, "osv-scalibr", "npm", "all.zip")
		if err = os.MkdirAll(filepath.Dir(dbfile), 0700); err != nil {
			return nil, err
		}
		if p.PreparedOSVDatabase != nil {
			if len(p.OSVNPMDatabase) != 0 {
				return nil, errors.New("ambiguous database source")
			}
			db := p.PreparedOSVDatabase
			if err = db.verifyExecutionPin(p.PreparedOSVPin, time.Now()); err != nil {
				return nil, err
			}
			if db.manifest.SHA256 != p.OSVNPMDatabaseSHA256 {
				return nil, errors.New("prepared database digest mismatch")
			}
			// Copy only the signed length from the anonymous descriptor into the
			// private mount, rehashing exactly the bytes the scanner will consume.
			f, e := os.OpenFile(dbfile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0400)
			if e != nil {
				return nil, e
			}
			hash := sha256.New()
			n, e := io.Copy(io.MultiWriter(f, hash), scannerContextReader{ctx: ctx, reader: io.NewSectionReader(db, 0, db.manifest.CompressedBytes)})
			closeErr := f.Close()
			if e != nil {
				return nil, e
			}
			if closeErr != nil {
				return nil, closeErr
			}
			databaseDigest = hex.EncodeToString(hash.Sum(nil))
			if n != db.manifest.CompressedBytes || databaseDigest != p.OSVNPMDatabaseSHA256 {
				return nil, errors.New("prepared mount digest mismatch")
			}
			if err = db.verifyExecutionPin(p.PreparedOSVPin, time.Now()); err != nil {
				return nil, err
			}
		} else {
			if len(p.OSVNPMDatabase) == 0 || len(p.OSVNPMDatabase) > maxSnapshotBytes {
				return nil, errors.New("invalid OSV database size")
			}
			db := append([]byte(nil), p.OSVNPMDatabase...)
			h := sha256.Sum256(db)
			databaseDigest = hex.EncodeToString(h[:])
			if databaseDigest != p.OSVNPMDatabaseSHA256 {
				return nil, errors.New("OSV database digest mismatch")
			}
			if err = os.WriteFile(dbfile, db, 0400); err != nil {
				return nil, err
			}
		}
		args = append(append(append([]string(nil), args[:len(args)-4]...), "--setenv", "OSV_SCANNER_LOCAL_DB_CACHE_DIRECTORY", "/database", "--ro-bind", dbdir, "/database"), args[len(args)-4:]...)
	}
	args = append(args, p.Args...)
	cmd := exec.CommandContext(ctx, "/usr/bin/bwrap", args...)
	cmd.WaitDelay = time.Second
	cmd.Env = []string{"LANG=C"}
	cmd.Dir = dir
	report, err := runBoundedScannerCommand(ctx, cmd)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// Nonzero exits are deliberately not qualified by this generic backend.
	// Tool-specific adapters must normalize findings within their trusted policy.
	exit := 0
	if err != nil {
		var exited *exec.ExitError
		if !p.AllowOSVNPMFindings || databaseDigest == "" || !errors.As(err, &exited) || exited.ExitCode() != 1 {
			return nil, fmt.Errorf("isolated scanner failed: %w", err)
		}
		exit = 1
	}
	if len(report) == 0 {
		return nil, errors.New("isolated scanner returned no report")
	}
	return &IsolatedScannerResult{Report: report, ExitCode: exit, ExecutableSHA256: exeDigest, SnapshotSHA256: digest, DatabaseSHA256: databaseDigest}, nil
}

// HostScannerEntry is a reviewed entry supplied by the host controller. The
// provenance digest identifies separately verified evidence; this constructor
// does not authenticate that evidence or load agent-controlled configuration.
type HostScannerEntry struct {
	Name             string
	License          string
	ExecutablePath   string
	ExecutableSHA256 string
	ProvenanceSHA256 string
	Args             []string
	Timeout          time.Duration
}

type HostScannerCatalog struct{ entries map[string]HostScannerEntry }

func validSHA256(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func NewHostScannerCatalog(entries []HostScannerEntry) (*HostScannerCatalog, error) {
	c := &HostScannerCatalog{entries: make(map[string]HostScannerEntry, len(entries))}
	for _, e := range entries {
		if !utf8.ValidString(e.Name) || !utf8.ValidString(e.ExecutablePath) || strings.ContainsRune(e.ExecutablePath, 0) {
			return nil, errors.New("scanner command identity must be valid UTF-8 without NUL")
		}
		for _, arg := range e.Args {
			if !utf8.ValidString(arg) || strings.ContainsRune(arg, 0) {
				return nil, errors.New("scanner argument must be valid UTF-8 without NUL")
			}
		}
		if e.Name == "" || len(e.Name) > 128 || strings.ContainsAny(e.Name, "/\\:\x00\r\n\t ") || !filepath.IsAbs(e.ExecutablePath) || !validSHA256(e.ExecutableSHA256) || !validSHA256(e.ProvenanceSHA256) || e.Timeout <= 0 || e.Timeout > 10*time.Minute || len(e.Args) > 128 {
			return nil, errors.New("invalid host scanner entry")
		}
		switch e.License {
		case "MIT", "Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "ISC":
		default:
			return nil, errors.New("scanner license not admitted")
		}
		if _, ok := c.entries[e.Name]; ok {
			return nil, errors.New("duplicate scanner entry")
		}
		e.Args = append([]string(nil), e.Args...)
		c.entries[e.Name] = e
	}
	return c, nil
}

// Run resolves only an operator-admitted scanner name; neither the executable
// path nor command arguments are accepted from the scan request. The caller
// must supply the expected snapshot digest from authoritative scheduler state.
func (c *HostScannerCatalog) Run(ctx context.Context, name, expectedSnapshot string, files []SnapshotFile) (*IsolatedScannerResult, error) {
	if c == nil {
		return nil, errors.New("no host scanner catalog")
	}
	if name == "osv-scanner" {
		return nil, errors.New("OSV requires its offline verdict adapter")
	}
	e, ok := c.entries[name]
	if !ok {
		return nil, errors.New("scanner not present in host catalog")
	}
	digest, err := c.PolicySHA256(name)
	if err != nil {
		return nil, err
	}
	result, err := runIsolatedScanner(ctx, isolatedScannerPolicy{ExecutablePath: e.ExecutablePath, ExecutableSHA256: e.ExecutableSHA256, SnapshotSHA256: expectedSnapshot, Args: e.Args, Timeout: e.Timeout, Admitted: true}, files)
	if err != nil {
		return nil, err
	}
	result.PolicySHA256 = digest
	return result, nil
}

// Trusted executable paths must refer to local regular files; cancellation is
// checked around filesystem calls but is not a kernel I/O deadline.
type scannerContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r scannerContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
func validateStaticScanner(payload []byte) error {
	f, err := elf.NewFile(bytes.NewReader(payload))
	if err != nil {
		return errors.New("scanner must be a static ELF executable")
	}
	if f.Type != elf.ET_EXEC && f.Type != elf.ET_DYN {
		return errors.New("scanner must be executable ELF")
	}
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP {
			return errors.New("scanner interpreter is not allowed")
		}
		if p.Type == elf.PT_DYNAMIC {
			return errors.New("scanner dynamic segment is not allowed")
		}
	}
	libs, err := f.ImportedLibraries()
	if err != nil || len(libs) != 0 {
		return errors.New("scanner external libraries are not allowed")
	}
	return nil
}

// PolicySHA256 measures the fixed effective command and isolation profile.
// The authoritative caller separately binds any scanner configuration bytes
// and vulnerability database bytes to the signed scan inputs.
func (c *HostScannerCatalog) PolicySHA256(name string) (string, error) {
	if c == nil {
		return "", errors.New("no host scanner catalog")
	}
	e, ok := c.entries[name]
	if !ok {
		return "", errors.New("unknown scanner policy")
	}
	policy := struct {
		Backend, Name, License, ExecutableName, ExecutableSHA256, ProvenanceSHA256 string
		Args                                                                       []string
		TimeoutNS                                                                  int64
		SnapshotBytes, SnapshotFiles, ExecutableBytes, ReportBytes, TemporaryBytes int
	}{"bubblewrap-static-v1", e.Name, e.License, filepath.Base(e.ExecutablePath), e.ExecutableSHA256, e.ProvenanceSHA256, append([]string{}, e.Args...), int64(e.Timeout), maxSnapshotBytes, maxSnapshotFiles, maxScannerBinary, maxLegacyReport, 64 << 20}
	b, err := json.Marshal(policy)
	if err != nil {
		return "", err
	}
	d := sha256.Sum256(append([]byte("dev-plane/host-scanner-policy/v1\x00"), b...))
	return hex.EncodeToString(d[:]), nil
}
