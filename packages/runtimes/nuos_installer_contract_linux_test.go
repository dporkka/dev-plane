package runtimes

import (
	"crypto/ed25519"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestNuOSInstallerFixtureRevisionAndTrust(t *testing.T) {
	f, sign := newInstallerFixture(t)
	next := strings.Repeat("b", 64)
	stage := sign("stage", 1, next, 2)
	if err := f.apply(stage, ""); err != nil {
		t.Fatal(err)
	}
	if err := f.apply(stage, ""); err == nil {
		t.Fatal("stale stage accepted")
	}
	boot := sign("observe-boot", 2, next, 2)
	if err := f.apply(boot, ""); err != nil {
		t.Fatal(err)
	}
	confirm := sign("confirm", 3, next, 2)
	wrong := confirm
	wrong.Candidate = strings.Repeat("c", 64)
	if err := f.apply(wrong, ""); err == nil {
		t.Fatal("tampered receipt accepted")
	}
	wrong = confirm
	wrong.Signature = make([]byte, ed25519.SignatureSize)
	if err := f.apply(wrong, ""); err == nil {
		t.Fatal("forged signature accepted")
	}
	wrong = confirm
	wrong.FixtureID = "wrong-host"
	if err := f.apply(wrong, ""); err == nil {
		t.Fatal("cross-fixture receipt accepted")
	}
	if err := f.apply(confirm, ""); err != nil {
		t.Fatal(err)
	}
	state := f.read(t)
	if state.Generation.Confirmed != next || state.Generation.Pending != "" || state.ConfirmedVersion != 2 || state.Generation.Revision != 4 {
		t.Fatalf("wrong confirmed state: %+v", state)
	}
	if err := f.apply(sign("stage", 4, strings.Repeat("a", 64), 1), ""); err == nil {
		t.Fatal("downgrade accepted")
	}
	if err := f.apply(confirm, ""); err == nil {
		t.Fatal("confirmation replay accepted")
	}
	if got := f.read(t); got != state {
		t.Fatalf("failed writes changed state: %+v", got)
	}
}

func TestNuOSInstallerFixtureConcurrentStage(t *testing.T) {
	f, sign := newInstallerFixture(t)
	a := sign("stage", 1, strings.Repeat("b", 64), 2)
	b := sign("stage", 1, strings.Repeat("c", 64), 3)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, r := range []installerFixtureReceipt{a, b} {
		wg.Add(1)
		go func(r installerFixtureReceipt) { defer wg.Done(); results <- f.apply(r, "") }(r)
	}
	wg.Wait()
	close(results)
	count := 0
	for err := range results {
		if err == nil {
			count++
		}
	}
	if count != 1 || f.read(t).Generation.Revision != 2 {
		t.Fatal("revision fence did not select exactly one writer")
	}
}

func TestNuOSInstallerFixtureInterruptedProcess(t *testing.T) {
	for _, point := range []string{"before-rename", "after-rename"} {
		t.Run(point, func(t *testing.T) {
			f, sign := newInstallerFixture(t)
			next := strings.Repeat("b", 64)
			if err := f.apply(sign("stage", 1, next, 2), ""); err != nil {
				t.Fatal(err)
			}
			if err := f.apply(sign("observe-boot", 2, next, 2), ""); err != nil {
				t.Fatal(err)
			}
			receipt := sign("confirm", 3, next, 2)
			input, err := json.Marshal(installerFixtureChild{Dir: f.dir, Key: f.key, ID: f.id, Receipt: receipt, Point: point})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(f.dir, "child.json")
			if err = os.WriteFile(path, input, 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestNuOSInstallerFixtureChild$")
			cmd.Env = []string{"NUOS_FIXTURE_CHILD=" + path}
			out, err := cmd.CombinedOutput()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 73 {
				t.Fatalf("expected interruption: %v %s", err, out)
			}
			state := f.read(t)
			if point == "before-rename" {
				if state.Generation.Revision != 3 || state.Generation.Pending != next || state.ConfirmedVersion != 1 {
					t.Fatalf("old state not preserved: %+v", state)
				}
				if err := f.apply(sign("rollback", 3, next, 2), ""); err != nil {
					t.Fatal(err)
				}
				state = f.read(t)
				if state.Generation.Confirmed != strings.Repeat("a", 64) || state.Generation.Pending != "" || state.ConfirmedVersion != 1 {
					t.Fatalf("rollback failed: %+v", state)
				}
			} else {
				if state.Generation.Revision != 4 || state.Generation.Confirmed != next || state.ConfirmedVersion != 2 {
					t.Fatalf("new state not preserved: %+v", state)
				}
				if err := f.apply(receipt, ""); err == nil {
					t.Fatal("replayed post-crash receipt accepted")
				}
			}
		})
	}
}

func TestNuOSInstallerFixtureChild(t *testing.T) {
	path := os.Getenv("NUOS_FIXTURE_CHILD")
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var child installerFixtureChild
	if err = json.Unmarshal(raw, &child); err != nil {
		t.Fatal(err)
	}
	f := installerFixture{dir: child.Dir, key: child.Key, id: child.ID}
	if err = f.apply(child.Receipt, child.Point); err != nil {
		t.Fatal(err)
	}
	t.Fatal("interruption not reached")
}
