package handlers

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestCanonicalPlacementRejectsPersistedDockerWorkspace(t *testing.T) {
	db := placementDB(t)
	if _, err := db.Exec(`UPDATE workspaces SET runtime_provider='docker' WHERE id='workspace-1'`); err != nil {
		t.Fatal(err)
	}
	f := &placementFixture{t: t}
	gate := &CanonicalRunPlacement{db: db, requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
	manager := NewRunLeaseManager(db, nil)
	called := false
	err := manager.Execute(context.Background(), "run-1", func(ctx context.Context) error {
		return gate.Execute(ctx, "run-1", func(context.Context) error { called = true; return nil })
	})
	if err == nil || called || len(f.requested) != 0 {
		t.Fatalf("incompatible persisted workspace reached admission: called=%v broker=%v err=%v", called, f.requested, err)
	}
}

func TestCanonicalPlacementDoesNotLaunchWithoutRenewalMargin(t *testing.T) {
	db := placementDB(t)
	f := &placementFixture{t: t}
	f.mutate = func(r *placementReservation) {
		r.ExpiresAtMS = uint64(time.Now().Add(6 * time.Second).UnixMilli())
		f.mutate = nil
	}
	gate := &CanonicalRunPlacement{db: db, requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
	manager := NewRunLeaseManager(db, nil)
	unsafeLaunch := false
	err := manager.Execute(context.Background(), "run-1", func(ctx context.Context) error {
		return gate.Execute(ctx, "run-1", func(context.Context) error {
			unsafeLaunch = !strings.Contains(strings.Join(f.requested, ","), renewSubject)
			return nil
		})
	})
	if unsafeLaunch {
		t.Fatalf("launched with six seconds remaining and no renewal: %v (err=%v)", f.requested, err)
	}
}

func TestCanonicalPlacementRenewDelay(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, tc := range []struct {
		remaining, want time.Duration
		denied          bool
	}{
		{90 * time.Second, 20 * time.Second, false},
		{15 * time.Second, 3 * time.Second, false},
		{12 * time.Second, 0, true},
		{6 * time.Second, 0, true},
		{-time.Second, 0, true},
	} {
		got, err := placementRenewDelay(now, uint64(now.Add(tc.remaining).UnixMilli()))
		if (err != nil) != tc.denied || got != tc.want {
			t.Fatalf("remaining=%s got=%s err=%v", tc.remaining, got, err)
		}
	}
}

func TestCanonicalPlacementRejectsChangedWorkspace(t *testing.T) {
	db := placementDB(t)
	f := &placementFixture{t: t}
	f.mutate = func(r *placementReservation) {
		if _, err := db.Exec("INSERT INTO workspaces VALUES ('other','local',NULL); UPDATE agent_runs SET workspace_id='other'"); err != nil {
			t.Fatal(err)
		}
		f.mutate = nil
	}
	gate := &CanonicalRunPlacement{db: db, requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
	called := false
	err := NewRunLeaseManager(db, nil).Execute(context.Background(), "run-1", func(ctx context.Context) error {
		return gate.Execute(ctx, "run-1", func(context.Context) error { called = true; return nil })
	})
	if err == nil || called {
		t.Fatalf("changed workspace admitted: %v %v", called, err)
	}
}

func TestCanonicalPlacementCancelsOnEarlyRenewalFailure(t *testing.T) {
	db := placementDB(t)
	f := &placementFixture{t: t}
	f.mutate = func(r *placementReservation) {
		r.ExpiresAtMS = uint64(time.Now().Add(13 * time.Second).UnixMilli())
		f.mutate = func(next *placementReservation) { next.ExpiresAtMS = 1 }
	}
	gate := &CanonicalRunPlacement{db: db, requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	start := time.Now()
	called := false
	err := NewRunLeaseManager(db, nil).Execute(ctx, "run-1", func(ctx context.Context) error {
		return gate.Execute(ctx, "run-1", func(ctx context.Context) error {
			called = true
			<-ctx.Done()
			return ctx.Err()
		})
	})
	if err == nil || !called || time.Since(start) >= 3*time.Second || !strings.Contains(strings.Join(f.requested, ","), renewSubject) || strings.Contains(strings.Join(f.requested, ","), releaseSubject) {
		t.Fatalf("expected early renewal failure and no release: %v %v %v", called, f.requested, err)
	}
}
