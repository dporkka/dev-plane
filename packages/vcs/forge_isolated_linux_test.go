//go:build linux

package vcs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolatedFixture(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "git-fixture")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nset -eu\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestIsolatedForgeScopeAndEnvironment(t *testing.T) {
	t.Setenv("NUGGIT_TEST_INHERITED", "secret-marker")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	scope := forgeFixture(ForgeNuggit)
	exe := isolatedFixture(t, `test -z "${NUGGIT_TEST_INHERITED:-}"
test "${GIT_CONFIG_NOSYSTEM}" = 1
test "${GIT_TERMINAL_PROMPT}" = 0
test "${GIT_CONFIG_GLOBAL}" = /dev/null
test "${GIT_CONFIG_COUNT:-0}" = 0
test "$HOME" = "$PWD"
printf '%s\trefs/heads/main\n' "`+strings.Repeat("a", 40)+`"`)
	r, err := NewIsolatedForgeRefReader(scope, exe, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	refs := []string{"refs/heads/main"}
	got, err := r.ReadRefs(context.Background(), scope, refs, nil)
	if err != nil || got.Refs[refs[0]] != strings.Repeat("a", 40) {
		t.Fatalf("observation: %+v %v", got, err)
	}
	wrong := scope
	wrong.Tenant = "other"
	if _, err := r.ReadRefs(context.Background(), wrong, refs, nil); err == nil {
		t.Fatal("unbound tenant accepted")
	}
	wrong = scope
	wrong.URL = "https://other.example.test/acme/app.git"
	if _, err := r.ReadRefs(context.Background(), wrong, refs, nil); err == nil {
		t.Fatal("unbound URL accepted")
	}
	if _, err := r.ReadRefs(context.Background(), scope, refs, map[string]string{"GIT_SSL_NO_VERIFY": "1"}); err == nil {
		t.Fatal("untrusted environment accepted")
	}
}

func TestIsolatedForgeOutputLimitsAndCancellation(t *testing.T) {
	scope := forgeFixture(ForgeNuggit)
	for _, tc := range []struct {
		name, body string
		deadline   time.Duration
	}{
		{"stdout overflow", "head -c 2097152 /dev/zero; sleep 10", 3 * time.Second},
		{"stderr overflow", "head -c 2097152 /dev/zero >&2; sleep 10", 3 * time.Second},
		{"deadline", "sleep 10", 100 * time.Millisecond},
		{"nonzero", "echo secret-marker >&2; exit 1", time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := NewIsolatedForgeRefReader(scope, isolatedFixture(t, tc.body), tc.deadline)
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			got, err := r.ReadRefs(context.Background(), scope, []string{"refs/heads/main"}, nil)
			if err == nil || len(got.Refs) != 0 || strings.Contains(err.Error(), "secret-marker") {
				t.Fatalf("fail closed: %+v %v", got, err)
			}
			if time.Since(start) > 4*time.Second {
				t.Fatal("subprocess did not terminate promptly")
			}
		})
	}
}

func TestIsolatedForgeConstructorRejectsInvalidConfig(t *testing.T) {
	scope := forgeFixture(ForgeNuggit)
	if _, err := NewIsolatedForgeRefReader(scope, "git", time.Second); err == nil {
		t.Fatal("relative executable")
	}
	if _, err := NewIsolatedForgeRefReader(scope, "/usr/bin/git", 0); err == nil {
		t.Fatal("unbounded deadline")
	}
	scope.URL = "https://secret@forge.example.test/acme/app.git"
	if _, err := NewIsolatedForgeRefReader(scope, "/usr/bin/git", time.Second); err == nil {
		t.Fatal("credential URL")
	}
}
