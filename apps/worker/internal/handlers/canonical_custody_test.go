package handlers

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCanonicalPlacementRefusesWorkWithoutDurableLaunchAndRetirementCustody(t *testing.T) {
	db := placementDB(t)
	broker := &placementFixture{t: t}
	gate := &CanonicalRunPlacement{db: db, requester: broker, config: placementConfigFixture()}
	manager := NewRunLeaseManager(db, nil)
	launched := false
	err := manager.Execute(context.Background(), "run-1", func(ctx context.Context) error {
		return gate.Execute(ctx, "run-1", func(context.Context) error {
			launched = true
			return nil
		})
	})
	if launched || len(broker.requested) != 0 || err == nil || !strings.Contains(err.Error(), "launch and retirement custody") {
		t.Fatalf("unverified lifecycle must not acquire or launch: launched=%t broker=%v err=%v", launched, broker.requested, err)
	}
}

func TestCanonicalPlacementBindsPinAndRequiresVerifiedRetirement(t *testing.T) {
	for _, step := range []string{"pin denied", "retirement denied", "retirement accepted"} {
		t.Run(step, func(t *testing.T) {
			db := placementDB(t)
			broker := &placementFixture{t: t}
			custody := &placementCustodyFixture{}
			switch step {
			case "pin denied":
				custody.pinErr = errors.New("durable pin not confirmed")
			case "retirement denied":
				custody.retireErr = errors.New("host has not proved quiescence")
			}
			gate := &CanonicalRunPlacement{db: db, requester: broker, config: placementConfigFixture(), custody: custody}
			calls := 0
			err := NewRunLeaseManager(db, nil).Execute(context.Background(), "run-1", func(ctx context.Context) error {
				return gate.Execute(ctx, "run-1", func(context.Context) error {
					calls++
					if len(custody.pinned) != 1 || len(custody.retired) != 0 {
						t.Fatal("executor ran outside pinned custody")
					}
					_, err := db.Exec("UPDATE agent_runs SET status='completed' WHERE id='run-1'")
					return err
				})
			})
			want := canonicalCustodyBinding{RunID: "run-1", WorkspaceID: "workspace-1", Fence: broker.fence}
			if len(custody.pinned) != 1 || custody.pinned[0] != want {
				t.Fatal("pin did not bind the exact run, workspace and fence")
			}
			if slices.Contains(broker.requested, releaseSubject) {
				t.Fatal("worker sent an ordinary release")
			}
			if step == "pin denied" {
				if calls != 0 || len(custody.retired) != 0 || !errors.Is(err, custody.pinErr) {
					t.Fatalf("unconfirmed pin reached launch or retirement: %d %v", calls, err)
				}
				return
			}
			if calls != 1 || len(custody.retired) != 1 || custody.retired[0] != want {
				t.Fatal("retirement did not bind the exact launched workload")
			}
			if err != nil && step == "retirement accepted" || step == "retirement denied" && !errors.Is(err, custody.retireErr) {
				t.Fatalf("unexpected result for %q: %v", step, err)
			}
		})
	}
}
