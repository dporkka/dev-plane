//go:build linux

package securityscan

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSnapshotIdentity(t *testing.T) {
	a := []SnapshotFile{{Path: "b.txt", Data: []byte("b")}, {Path: "a.txt", Data: []byte("a")}}
	x, e := SnapshotSHA256(a)
	if e != nil {
		t.Fatal(e)
	}
	y, e := SnapshotSHA256([]SnapshotFile{a[1], a[0]})
	if e != nil || x != y {
		t.Fatal("unstable digest", e)
	}
	for _, bad := range [][]SnapshotFile{{{Path: "../escape"}}, {{Path: "/absolute"}}, {{Path: ".git/config"}}, {{Path: "a"}, {Path: "a"}}, {{Path: "a"}, {Path: "a/b"}}, {{Path: "x\\y"}}} {
		if _, e := SnapshotSHA256(bad); e == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}

func TestIsolatedScannerAdmission(t *testing.T) {
	files := []SnapshotFile{{Path: "source.txt", Data: []byte("synthetic-input")}}
	d, e := SnapshotSHA256(files)
	if e != nil {
		t.Fatal(e)
	}
	binary, e := os.ReadFile("/usr/bin/busybox")
	if e != nil {
		t.Skip("static synthetic fixture unavailable")
	}
	sum := sha256.Sum256(binary)
	p := isolatedScannerPolicy{ExecutablePath: "/usr/bin/busybox", ExecutableSHA256: hex.EncodeToString(sum[:]), SnapshotSHA256: d, Args: []string{"sh", "-ec", `test "$(/tool/busybox cat /input/source.txt)" = synthetic-input; test ! -e /etc/passwd; test -z "${SCANNER_SYNTHETIC_TOKEN:-}"; test "$(/tool/busybox wc -l </proc/net/route)" -eq 1; if (echo changed >/input/source.txt) 2>/dev/null; then exit 1; fi; if (echo changed >/unexpected) 2>/dev/null; then exit 1; fi; echo private >/tmp/output; test -r /tmp/output; printf '["isolated"]'`}, Timeout: 5 * time.Second, Admitted: true}
	// Rejections must be deterministic even on hosts without Bubblewrap.
	bad := p
	bad.Admitted = false
	if _, e := runIsolatedScanner(context.Background(), bad, files); e == nil {
		t.Fatal("disabled candidate executed")
	}
	bad = p
	bad.ExecutableSHA256 = strings.Repeat("0", 64)
	if _, e := runIsolatedScanner(context.Background(), bad, files); e == nil {
		t.Fatal("wrong binary admitted")
	}
	bad = p
	bad.SnapshotSHA256 = strings.Repeat("0", 64)
	if _, e := runIsolatedScanner(context.Background(), bad, files); e == nil {
		t.Fatal("wrong snapshot admitted")
	}
	if os.Getenv("DEVPLANE_ISOLATION_FIXTURE") != "1" {
		t.Log("admission negatives verified; actual namespace fixture is opt-in")
		return
	}
	t.Setenv("SCANNER_SYNTHETIC_TOKEN", "synthetic-test-token")
	r, e := runIsolatedScanner(context.Background(), p, files)
	if e != nil {
		t.Fatal(e)
	}
	if r.ExitCode != 0 || string(r.Report) != `["isolated"]` {
		t.Fatalf("unexpected fixture: %+v", r)
	}
}

func TestHostCatalogRejectsUntrustedInputs(t *testing.T) {
	digest := strings.Repeat("a", 64)
	good := HostScannerEntry{Name: "osv-scanner", License: "Apache-2.0", ExecutablePath: "/opt/devplane/scanners/osv-scanner", ExecutableSHA256: digest, ProvenanceSHA256: digest, Args: []string{"scan", "--offline", "/input"}, Timeout: time.Minute}
	for _, bad := range []HostScannerEntry{{}, func() HostScannerEntry { e := good; e.License = "AGPL-3.0"; return e }(), func() HostScannerEntry { e := good; e.ProvenanceSHA256 = ""; return e }(), func() HostScannerEntry { e := good; e.ExecutablePath = "osv-scanner"; return e }()} {
		if _, e := NewHostScannerCatalog([]HostScannerEntry{bad}); e == nil {
			t.Fatal("untrusted entry accepted")
		}
	}
	if _, e := NewHostScannerCatalog([]HostScannerEntry{good, good}); e == nil {
		t.Fatal("duplicate scanner admitted")
	}
	c, e := NewHostScannerCatalog([]HostScannerEntry{good})
	if e != nil {
		t.Fatal(e)
	}
	good.Args[0] = "modified"
	if c.entries["osv-scanner"].Args[0] != "scan" {
		t.Fatal("caller mutated catalog arguments")
	}
	if _, e := c.Run(context.Background(), "missing", digest, nil); e == nil {
		t.Fatal("unlisted scanner accepted")
	}
}

func TestIsolatedPreparationCancellationAndFIFO(t *testing.T) {
	files := []SnapshotFile{{Path: "x.txt", Data: []byte("fixture")}}
	d, e := SnapshotSHA256(files)
	if e != nil {
		t.Fatal(e)
	}
	p := isolatedScannerPolicy{ExecutablePath: filepath.Join(t.TempDir(), "missing"), ExecutableSHA256: strings.Repeat("a", 64), SnapshotSHA256: d, Timeout: time.Second, Admitted: true}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := runIsolatedScanner(ctx, p, files); !errors.Is(e, context.Canceled) {
		t.Fatalf("preparation ignored cancellation: %v", e)
	}
	p.ExecutablePath = filepath.Join(t.TempDir(), "fifo")
	if e := syscall.Mkfifo(p.ExecutablePath, 0600); e != nil {
		t.Fatal(e)
	}
	ch := make(chan error, 1)
	go func() { _, e := runIsolatedScanner(context.Background(), p, files); ch <- e }()
	select {
	case e := <-ch:
		if e == nil {
			t.Fatal("non-regular executable accepted")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("FIFO blocked scanner preparation")
	}
}

func TestHostPolicyDigestBindsEffectiveArguments(t *testing.T) {
	digest := strings.Repeat("a", 64)
	e := HostScannerEntry{Name: "osv-scanner", License: "Apache-2.0", ExecutablePath: "/opt/scanners/osv-scanner", ExecutableSHA256: digest, ProvenanceSHA256: digest, Args: []string{"scan", "--offline", "/input"}, Timeout: time.Minute}
	catalog, err := NewHostScannerCatalog([]HostScannerEntry{e})
	if err != nil {
		t.Fatal(err)
	}
	original, err := catalog.PolicySHA256(e.Name)
	if err != nil {
		t.Fatal(err)
	}
	e.Args[1] = "--different-mode"
	changed, err := NewHostScannerCatalog([]HostScannerEntry{e})
	if err != nil {
		t.Fatal(err)
	}
	next, err := changed.PolicySHA256(e.Name)
	if err != nil || next == original {
		t.Fatal("argument change did not invalidate policy identity", err)
	}
	again, err := catalog.PolicySHA256(e.Name)
	if err != nil || again != original {
		t.Fatal("caller mutated original policy identity", err)
	}
	if _, err := catalog.PolicySHA256("unknown"); err == nil {
		t.Fatal("unknown catalog policy accepted")
	}
}

func TestStaticScannerRejectsScriptAndInterpreter(t *testing.T) {
	if validateStaticScanner([]byte("#!/bin/sh\nexit 0")) == nil {
		t.Fatal("script accepted as static ELF")
	}
	// Minimal ELF64 executable header with a PT_INTERP program header.
	payload := make([]byte, 136)
	copy(payload, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(payload[16:], 2)
	binary.LittleEndian.PutUint16(payload[18:], 62)
	binary.LittleEndian.PutUint32(payload[20:], 1)
	binary.LittleEndian.PutUint64(payload[32:], 64)
	binary.LittleEndian.PutUint16(payload[52:], 64)
	binary.LittleEndian.PutUint16(payload[54:], 56)
	binary.LittleEndian.PutUint16(payload[56:], 1)
	binary.LittleEndian.PutUint16(payload[58:], 64)
	binary.LittleEndian.PutUint32(payload[64:], 3)
	binary.LittleEndian.PutUint64(payload[72:], 120)
	binary.LittleEndian.PutUint64(payload[96:], 16)
	binary.LittleEndian.PutUint64(payload[104:], 16)
	copy(payload[120:], []byte("/lib/ld.so\x00"))
	if err := validateStaticScanner(payload); err == nil || !strings.Contains(err.Error(), "interpreter") {
		t.Fatalf("interpreter not explicitly rejected: %v", err)
	}
}

func TestStaticScannerRejectsSectionlessDynamicSegment(t *testing.T) {
	payload := make([]byte, 152)
	copy(payload, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(payload[16:], 2)
	binary.LittleEndian.PutUint16(payload[18:], 62)
	binary.LittleEndian.PutUint32(payload[20:], 1)
	binary.LittleEndian.PutUint64(payload[32:], 64)
	binary.LittleEndian.PutUint16(payload[52:], 64)
	binary.LittleEndian.PutUint16(payload[54:], 56)
	binary.LittleEndian.PutUint16(payload[56:], 1)
	binary.LittleEndian.PutUint16(payload[58:], 64)
	binary.LittleEndian.PutUint32(payload[64:], 2)
	binary.LittleEndian.PutUint64(payload[72:], 120)
	binary.LittleEndian.PutUint64(payload[96:], 32)
	binary.LittleEndian.PutUint64(payload[104:], 32)
	binary.LittleEndian.PutUint64(payload[120:], 1)
	binary.LittleEndian.PutUint64(payload[128:], 1)
	if err := validateStaticScanner(payload); err == nil {
		t.Fatal("sectionless PT_DYNAMIC accepted")
	}
}

func TestHostCatalogRejectsNoncanonicalCommandStrings(t *testing.T) {
	d := strings.Repeat("a", 64)
	entry := HostScannerEntry{Name: "scanner", License: "MIT", ExecutablePath: "/opt/scanner", ExecutableSHA256: d, ProvenanceSHA256: d, Timeout: time.Minute}
	for _, change := range []func(*HostScannerEntry){func(e *HostScannerEntry) { e.Args = []string{"bad\xff"} }, func(e *HostScannerEntry) { e.ExecutablePath = "/opt/bad\xff" }, func(e *HostScannerEntry) { e.Name = "bad\xff" }, func(e *HostScannerEntry) { e.Args = []string{"bad\x00"} }, func(e *HostScannerEntry) { e.ExecutablePath = "/opt/scanner\x00" }} {
		e := entry
		change(&e)
		if _, err := NewHostScannerCatalog([]HostScannerEntry{e}); err == nil {
			t.Fatal("noncanonical command accepted")
		}
	}
}
