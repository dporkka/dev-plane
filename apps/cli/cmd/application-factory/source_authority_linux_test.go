//go:build linux

package main

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

type sourceControlInfo struct {
	mode os.FileMode
	uid  uint32
}

func (f sourceControlInfo) Name() string       { return "fixture" }
func (f sourceControlInfo) Size() int64        { return 1 }
func (f sourceControlInfo) Mode() os.FileMode  { return f.mode }
func (f sourceControlInfo) ModTime() time.Time { return time.Time{} }
func (f sourceControlInfo) IsDir() bool        { return f.mode.IsDir() }
func (f sourceControlInfo) Sys() any           { return &syscall.Stat_t{Uid: f.uid} }
func TestSourceControlOwnership(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode os.FileMode
		uid  uint32
		want bool
	}{
		{"root readable", 0644, 0, true}, {"root directory", os.ModeDir | 0755, 0, true},
		{"agent owner", 0600, 1000, false}, {"group writable", 0664, 0, false},
		{"world writable", 0666, 0, false}, {"shared directory", os.ModeDir | 0777, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := rootControlled(sourceControlInfo{tc.mode, tc.uid}); got != tc.want {
				t.Fatalf("root custody=%v want %v", got, tc.want)
			}
		})
	}
}

func TestSourceControlActualAncestors(t *testing.T) {
	for _, tc := range []struct {
		filename string
		want     []string
		valid    bool
	}{
		{"/etc/dev-plane/source-authority.pub", []string{"/etc/dev-plane", "/etc", "/"}, true},
		{"/etc/dev-plane/revocations/current/state.json", []string{"/etc/dev-plane/revocations/current", "/etc/dev-plane/revocations", "/etc/dev-plane", "/etc", "/"}, true},
		{"relative/file", nil, false}, {"/etc/dev-plane/../file", nil, false}, {"/", nil, false},
	} {
		t.Run(tc.filename, func(t *testing.T) {
			got, e := sourceControlAncestors(tc.filename)
			if (e == nil) != tc.valid || !slices.Equal(got, tc.want) {
				t.Fatalf("unexpected ancestors %v %v", got, e)
			}
		})
	}
}

func TestSourceControlRejectsActualUntrustedPath(t *testing.T) {
	// A real fixture-owned directory is not a root-controlled authority. Never
	// create or replace an actual /etc authority or revocation file in tests.
	d := t.TempDir()
	f := filepath.Join(d, "revocations.json")
	if e := os.WriteFile(f, []byte(`{}`), 0600); e != nil {
		t.Fatal(e)
	}
	if os.Geteuid() != 0 {
		if _, e := readSourceControlFile(f, 96<<10); e == nil {
			t.Fatal("unprivileged authority path admitted")
		}
	}
	// Writable ancestors are untrusted regardless of the test UID. This
	// fixture never changes any path outside the test-owned directory.
	writable := filepath.Join(d, "writable")
	if e := os.Mkdir(writable, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Chmod(writable, 0777); e != nil {
		t.Fatal(e)
	}
	unsafeFile := filepath.Join(writable, "revocations.json")
	if e := os.WriteFile(unsafeFile, []byte(`{}`), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := readSourceControlFile(unsafeFile, 96<<10); e == nil {
		t.Fatal("writable authority ancestor admitted")
	}
	link := filepath.Join(d, "link")
	if e := os.Symlink(f, link); e != nil {
		t.Fatal(e)
	}
	if _, e := readSourceControlFile(link, 96<<10); e == nil {
		t.Fatal("symbolic-link authority admitted")
	}
}
