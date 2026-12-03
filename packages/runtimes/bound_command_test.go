package runtimes

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type boundGateFixture struct {
	checks, redeems int
	denyCheck       int
	redeemErr       error
	redeemed        string
}

func (g *boundGateFixture) Check(ctx context.Context, s BoundCommandScope) error {
	g.checks++
	if g.checks == g.denyCheck {
		return errors.New("lease lost")
	}
	return ctx.Err()
}
func (g *boundGateFixture) Redeem(ctx context.Context, s BoundCommandScope, d string) error {
	g.redeems++
	g.redeemed = d
	return g.redeemErr
}

func TestBoundLocalCommand(t *testing.T) {
	p := &LocalProvider{sessions: map[string]*localSession{"s1": {id: "s1", workspaceID: "repo", worktreePath: t.TempDir(), status: "ready"}}}
	scope := BoundCommandScope{WorkerID: "worker", ReservationID: "reservation", Generation: 2, RunID: "run", RepositoryID: "repo", SessionID: "s1", PlacementID: "placement", PlacementEpoch: 1, HolderSHA256: strings.Repeat("a", 64)}
	cmd := Command{Args: []string{"echo", "fixture"}, Timeout: time.Second}
	d, e := BoundCommandDigest(scope, cmd)
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		name            string
		modify          func(*BoundCommandScope, *Command, *boundGateFixture)
		checks, redeems int
		ok              bool
	}{
		{"allowed", func(*BoundCommandScope, *Command, *boundGateFixture) {}, 2, 1, true},
		{"argv mutation", func(_ *BoundCommandScope, c *Command, _ *boundGateFixture) { c.Args[1] = "other" }, 0, 0, false},
		{"timeout mutation", func(_ *BoundCommandScope, c *Command, _ *boundGateFixture) { c.Timeout *= 2 }, 0, 0, false},
		{"foreign generation", func(s *BoundCommandScope, _ *Command, _ *boundGateFixture) { s.Generation++ }, 0, 0, false},
		{"foreign repository", func(s *BoundCommandScope, _ *Command, _ *boundGateFixture) { s.RepositoryID = "other" }, 0, 0, false},
		{"foreign holder", func(s *BoundCommandScope, _ *Command, _ *boundGateFixture) { s.HolderSHA256 = strings.Repeat("b", 64) }, 0, 0, false},
		{"shell", func(_ *BoundCommandScope, c *Command, _ *boundGateFixture) { c.UnsafeShell = true }, 0, 0, false},
		{"env override", func(_ *BoundCommandScope, c *Command, _ *boundGateFixture) { c.Env = map[string]string{"PATH": "/tmp"} }, 0, 0, false},
		{"dir override", func(_ *BoundCommandScope, c *Command, _ *boundGateFixture) { c.Dir = ".." }, 0, 0, false},
		{"lease denied", func(_ *BoundCommandScope, _ *Command, g *boundGateFixture) { g.denyCheck = 1 }, 1, 0, false},
		{"redeem denied", func(_ *BoundCommandScope, _ *Command, g *boundGateFixture) { g.redeemErr = errors.New("uncertain") }, 1, 1, false},
		{"lease lost after redemption", func(_ *BoundCommandScope, _ *Command, g *boundGateFixture) { g.denyCheck = 2 }, 2, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := scope
			c := cmd
			c.Args = append([]string(nil), cmd.Args...)
			g := &boundGateFixture{}
			tc.modify(&s, &c, g)
			r, err := p.ExecuteBoundCommand(context.Background(), s, c, d, g)
			if (err == nil) != tc.ok || g.checks != tc.checks || g.redeems != tc.redeems {
				t.Fatalf("err=%v checks=%d redeems=%d", err, g.checks, g.redeems)
			}
			if tc.ok && (r == nil || r.Stdout != "fixture\n" || g.redeemed != d) {
				t.Fatalf("unexpected output %+v", r)
			}
			if !tc.ok && r != nil {
				t.Fatal("denied command produced execution result")
			}
		})
	}
}
