package hostbudget

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type fakeBudget struct {
	allow bool
	err   error
	calls int
}

func (f *fakeBudget) CheckRunStart(context.Context, string) (bool, string, error) {
	f.calls++
	return f.allow, "upstream", f.err
}
func script(t *testing.T, code string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "guard")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+code+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestAllowed(t *testing.T) {
	f := &fakeBudget{allow: true}
	b, e := New(f, script(t, "test \"$1\" = check && test \"$2\" = 10"), 10, "local")
	if e != nil {
		t.Fatal(e)
	}
	ok, _, e := b.CheckRunStart(context.Background(), "run")
	if !ok || e != nil || f.calls != 1 {
		t.Fatalf("allow=%v err=%v calls=%d", ok, e, f.calls)
	}
}
func TestDenied(t *testing.T) {
	f := &fakeBudget{allow: true}
	b, e := New(f, script(t, "exit 75"), 10, "local")
	if e != nil {
		t.Fatal(e)
	}
	ok, reason, e := b.CheckRunStart(context.Background(), "run")
	if ok || e != nil || reason == "" {
		t.Fatalf("%v %q %v", ok, reason, e)
	}
}
func TestUpstreamDenied(t *testing.T) {
	f := &fakeBudget{}
	b, e := New(f, script(t, "exit 99"), 10, "local")
	if e != nil {
		t.Fatal(e)
	}
	ok, reason, e := b.CheckRunStart(context.Background(), "run")
	if ok || e != nil || reason != "upstream" {
		t.Fatalf("%v %q %v", ok, reason, e)
	}
}
func TestUnexpectedExit(t *testing.T) {
	b, e := New(&fakeBudget{allow: true}, script(t, "exit 1"), 10, "local")
	if e != nil {
		t.Fatal(e)
	}
	ok, _, e := b.CheckRunStart(context.Background(), "run")
	if ok || e == nil {
		t.Fatal("unexpected success")
	}
}
func TestInvalidConfiguration(t *testing.T) {
	for _, runtime := range []string{"remote", "docker", ""} {
		if _, e := New(&fakeBudget{allow: true}, "/guard", 10, runtime); e == nil {
			t.Fatalf("accepted %q", runtime)
		}
	}
	if _, e := New(&fakeBudget{allow: true}, "guard", 10, "local"); e == nil {
		t.Fatal("relative path accepted")
	}
	if _, e := New(&fakeBudget{allow: true}, "/guard", 0, "local"); e == nil {
		t.Fatal("invalid budget accepted")
	}
}
func TestUpstreamError(t *testing.T) {
	want := errors.New("upstream error")
	b, e := New(&fakeBudget{err: want}, script(t, "exit 0"), 10, "local")
	if e != nil {
		t.Fatal(e)
	}
	ok, _, e := b.CheckRunStart(context.Background(), "run")
	if ok || !errors.Is(e, want) {
		t.Fatalf("%v %v", ok, e)
	}
}
