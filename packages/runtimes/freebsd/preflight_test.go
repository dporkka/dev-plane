package freebsd

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestProbeFailsClosedOffFreeBSD(t *testing.T) {
	calls := 0
	_, err := probe(context.Background(), "linux", "zroot/factory/workspaces", "zroot/factory/templates/base@pinned", func(context.Context, string, ...string) (string, error) { calls++; return "", nil })
	if err == nil || calls != 0 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}
func TestProbeRejectsUnsafeDatasetBeforeCommands(t *testing.T) {
	for _, target := range []string{"-r", "zroot", "zroot/factory/../workspaces", "zroot/factory/workspaces;id", "zroot/factory/workspaces@oops"} {
		calls := 0
		_, err := probe(context.Background(), "freebsd", target, "zroot/factory/templates/base@pinned", func(context.Context, string, ...string) (string, error) { calls++; return "", nil })
		if err == nil || calls != 0 {
			t.Fatalf("target=%q err=%v calls=%d", target, err, calls)
		}
	}
}
func TestAdmissionRejectsUnsafeFacts(t *testing.T) {
	good := Facts{PoolCapacity: 40, AvailableBytes: 32 << 30, Racct: true, Host: true, WorkspaceWritable: true, SnapshotPresent: true}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Facts){
		func(f *Facts) { f.PoolCapacity = 80 }, func(f *Facts) { f.AvailableBytes = 19 << 30 }, func(f *Facts) { f.Racct = false }, func(f *Facts) { f.Host = false }, func(f *Facts) { f.WorkspaceWritable = false }, func(f *Facts) { f.SnapshotPresent = false }, func(f *Facts) { f.PoolCapacity = -1 },
	} {
		f := good
		mutate(&f)
		if f.Validate() == nil {
			t.Fatalf("accepted %+v", f)
		}
	}
}
func TestProbeReadsExactFacts(t *testing.T) {
	run := func(_ context.Context, path string, args ...string) (string, error) {
		switch path + " " + strings.Join(args, " ") {
		case "/sbin/sysctl -n security.jail.jailed":
			return "0\n", nil
		case "/sbin/sysctl -n kern.racct.enable":
			return "1\n", nil
		case "/sbin/zpool list -Hp -o capacity zroot":
			return "42\n", nil
		case "/sbin/zfs get -Hp -o value available zroot/factory/workspaces":
			return "34359738368\n", nil
		case "/sbin/zfs get -Hp -o value readonly zroot/factory/workspaces":
			return "off\n", nil
		case "/sbin/zfs list -Hp -t snapshot -o name zroot/factory/templates/base@pinned":
			return "zroot/factory/templates/base@pinned\n", nil
		default:
			return "", errors.New("unexpected command")
		}
	}
	f, err := probe(context.Background(), "freebsd", "zroot/factory/workspaces", "zroot/factory/templates/base@pinned", run)
	if err != nil || f.Validate() != nil || f.PoolCapacity != 42 || f.AvailableBytes != 32<<30 {
		t.Fatalf("facts=%+v err=%v", f, err)
	}
}
func TestProbeRejectsMalformedOrUnavailableFacts(t *testing.T) {
	for _, bad := range []string{"42\n99", "42%", "unknown", "-1", "101"} {
		_, err := probe(context.Background(), "freebsd", "zroot/factory/workspaces", "zroot/factory/templates/base@pinned", func(_ context.Context, p string, a ...string) (string, error) {
			if p == "/sbin/sysctl" {
				return "0", nil
			}
			return bad, nil
		})
		if err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	_, err := probe(context.Background(), "freebsd", "zroot/factory/workspaces", "zroot/factory/templates/base@pinned", func(context.Context, string, ...string) (string, error) { return "", errors.New("unavailable") })
	if err == nil {
		t.Fatal("accepted failed probe")
	}
}
