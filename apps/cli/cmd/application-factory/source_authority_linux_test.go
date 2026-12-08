//go:build linux

package main

import (
	"os"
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
