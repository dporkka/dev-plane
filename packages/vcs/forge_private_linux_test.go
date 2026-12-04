//go:build linux

package vcs

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPrivateForgeRealGitTLS(t *testing.T) {
	const fixtureBearer = "fixture-only-bearer"
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("/usr/bin/git", append([]string{"-C", dir, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid"}, args...)...)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "LC_ALL=C"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git fixture: %v %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("commit", "--allow-empty", "-qm", "fixture")
	oid := git("rev-parse", "HEAD")
	var requests, redirected atomic.Int32
	var redirect atomic.Bool
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Add(1); w.WriteHeader(500) }))
	defer other.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+fixtureBearer || r.URL.Path != "/acme/app.git/info/refs" || r.URL.Query().Get("service") != "git-upload-pack" {
			http.Error(w, "denied", 401)
			return
		}
		if redirect.Load() {
			http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
			return
		}
		cmd := exec.Command("/usr/bin/git", "upload-pack", "--stateless-rpc", "--advertise-refs", dir)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "LC_ALL=C"}
		out, err := cmd.Output()
		if err != nil {
			http.Error(w, "fixture failed", 500)
			return
		}
		w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
		_, _ = w.Write([]byte("001e# service=git-upload-pack\n0000"))
		_, _ = w.Write(out)
	}))
	defer srv.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	scope := ForgeRefScope{Provider: ForgeNuggit, Instance: "fixture", Tenant: "tenant-a", Repository: "acme/app", URL: srv.URL + "/acme/app.git"}
	r, err := NewPrivateForgeRefReader(scope, "/usr/bin/git", 5*time.Second, "credential-a", fixtureBearer, ca)
	if err != nil {
		t.Fatal(err)
	}
	refs := []string{"refs/heads/main"}
	got, err := r.ReadRefs(context.Background(), scope, "credential-a", refs)
	if err != nil || got.Refs[refs[0]] != oid {
		t.Fatalf("real private TLS read failed: %+v %v", got, err)
	}
	before := requests.Load()
	wrong := scope
	wrong.Tenant = "tenant-b"
	if _, err = r.ReadRefs(context.Background(), wrong, "credential-a", refs); err == nil {
		t.Fatal("wrong tenant accepted")
	}
	if _, err = r.ReadRefs(context.Background(), scope, "credential-b", refs); err == nil {
		t.Fatal("wrong credential accepted")
	}
	if requests.Load() != before {
		t.Fatal("rejected identity made a network request")
	}
	redirect.Store(true)
	if _, err = r.ReadRefs(context.Background(), scope, "credential-a", refs); err == nil || strings.Contains(err.Error(), fixtureBearer) {
		t.Fatalf("redirect/error not rejected: %v", err)
	}
	if redirected.Load() != 0 {
		t.Fatal("redirect followed")
	}
}

func TestPrivateForgeCredentialValidation(t *testing.T) {
	scope := forgeFixture(ForgeNuggit)
	for _, bearer := range []string{"", "fixture\n[http]", "x y", "x\"y", strings.Repeat("x", 8193)} {
		if _, err := NewPrivateForgeRefReader(scope, "/usr/bin/git", time.Second, "credential", bearer, ""); err == nil {
			t.Fatal("invalid credential accepted")
		}
	}
	if _, err := NewPrivateForgeRefReader(scope, "/usr/bin/git", time.Second, "", "fixture", ""); err == nil {
		t.Fatal("empty binding")
	}
	scope.URL = "https://forge.example.test/other/../acme/app.git"
	if _, err := NewPrivateForgeRefReader(scope, "/usr/bin/git", time.Second, "credential", "fixture", ""); err == nil {
		t.Fatal("ambiguous path accepted")
	}
}

func TestPrivateForgeCredentialCustody(t *testing.T) {
	scope := forgeFixture(ForgeNuggit)
	marker := filepath.Join(t.TempDir(), "workspace-path")
	exe := isolatedFixture(t, `case "$*" in *fixture-only-bearer*) exit 7;; esac
 if env | grep -q fixture-only-bearer; then exit 8; fi
 test "$(stat -c %a "$GIT_CONFIG_GLOBAL")" = 600
 test "$(stat -c %a "$HOME")" = 700
 case "$HOME" in /dev/shm/nuggit-ref-*) ;; *) exit 9;; esac
 grep -q '^.*Authorization: Bearer fixture-only-bearer$' "$GIT_CONFIG_GLOBAL"
 printf '%s' "$HOME" > "`+marker+`"
 printf '%s\trefs/heads/main\n' "`+strings.Repeat("a", 40)+`"`)
	r, err := NewPrivateForgeRefReader(scope, exe, time.Second, "credential-a", "fixture-only-bearer", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.ReadRefs(context.Background(), scope, "credential-a", []string{"refs/heads/main"})
	if err != nil || got.Refs["refs/heads/main"] != strings.Repeat("a", 40) {
		t.Fatalf("private fixture: %+v %v", got, err)
	}
	dir, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(string(dir)); !os.IsNotExist(err) {
		t.Fatal("transient private workspace not removed")
	}
}
