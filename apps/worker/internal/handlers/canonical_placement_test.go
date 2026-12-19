package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/nats-io/nats.go"
)

const releaseSubject = "nlc.placement.reservation.release"

type placementCustodyFixture struct {
	pinned, retired   []canonicalCustodyBinding
	pinErr, retireErr error
}

func (f *placementCustodyFixture) PinBeforeLaunch(_ context.Context, b canonicalCustodyBinding) error {
	f.pinned = append(f.pinned, b)
	return f.pinErr
}
func (f *placementCustodyFixture) VerifyAndRetire(_ context.Context, b canonicalCustodyBinding) error {
	f.retired = append(f.retired, b)
	return f.retireErr
}

type placementFixture struct {
	t         *testing.T
	mutate    func(*placementReservation)
	denied    bool
	requested []string
	fence     reservationFence
	original  placementReservation
}

func (f *placementFixture) RequestWithContext(_ context.Context, subject string, payload []byte) (*nats.Msg, error) {
	f.requested = append(f.requested, subject)
	var reply any
	switch subject {
	case acquireSubject:
		var req reservationAcquire
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		r := placementReservation{ReservationID: req.Request.ConsumerID + "@1", ProviderID: "build-1", HolderID: req.HolderID, Epoch: 1,
			ExpiresAtMS: uint64(time.Now().Add(placementTTL).UnixMilli()), ProviderGeneration: 2, Request: req.Request}
		if f.mutate != nil {
			f.mutate(&r)
		}
		f.fence = r.fence()
		f.original = r
		reply = acquireResponse{Reservation: &r}
	case renewSubject:
		var req reservationRenew
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		if req.Fence != f.fence || req.TTLMS != uint64(placementTTL.Milliseconds()) {
			f.t.Fatal("renewal did not carry exact fence and TTL")
		}
		r := f.original
		r.ExpiresAtMS = uint64(time.Now().Add(placementTTL).UnixMilli())
		if f.mutate != nil {
			f.mutate(&r)
		}
		f.fence = r.fence()
		reply = acquireResponse{Reservation: &r}
	case validateSubject:
		var req reservationCheck
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		if req.Fence != f.fence {
			f.t.Fatalf("wrong fence in request: %+v", req.Fence)
		}
		reply = checkResponse{Valid: !f.denied}
	default:
		return nil, errors.New("unexpected fixture subject")
	}
	raw, err := json.Marshal(reply)
	return &nats.Msg{Data: raw}, err
}
func placementConfigFixture() CanonicalPlacementConfig {
	return CanonicalPlacementConfig{NodeID: "build-1", Region: "r", Cell: "c", VCPU: 1, MemoryMB: 768, DiskGB: 8}
}
func placementDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`CREATE TABLE workspaces(id TEXT PRIMARY KEY,runtime_provider TEXT,deleted_at TIMESTAMP);
 INSERT INTO workspaces VALUES('workspace-1','local',NULL);
 CREATE TABLE agent_runs (id TEXT PRIMARY KEY,status TEXT,metadata TEXT,workspace_id TEXT,
 execution_lease_token TEXT,execution_lease_expires_at TIMESTAMP,execution_heartbeat_at TIMESTAMP,recovery_review_required_at TIMESTAMP);
 INSERT INTO agent_runs(id,status,metadata,workspace_id) VALUES('run-1','queued','{"admission":{"policy":"existing"}}','workspace-1');`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}
func TestCanonicalPlacementRequiresExecutionLease(t *testing.T) {
	db := placementDB(t)
	f := &placementFixture{t: t}
	gate := &CanonicalRunPlacement{db: db, requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
	called := false
	err := gate.Execute(context.Background(), "run-1", func(context.Context) error { called = true; return nil })
	if err == nil || called || len(f.requested) != 0 {
		t.Fatal("missing lease was not rejected before broker request")
	}
}
func TestCanonicalPlacementBindsActualLeaseAndPersistsReceiptBeforeExecutor(t *testing.T) {
	db := placementDB(t)
	f := &placementFixture{t: t}
	gate := &CanonicalRunPlacement{db: db, requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
	manager := NewRunLeaseManager(db, nil)
	calls := 0
	err := manager.Execute(context.Background(), "run-1", func(ctx context.Context) error {
		return gate.Execute(ctx, "run-1", func(ctx context.Context) error {
			calls++
			var token, raw string
			if err := db.QueryRow("SELECT execution_lease_token,metadata FROM agent_runs WHERE id='run-1'").Scan(&token, &raw); err != nil {
				t.Fatal(err)
			}
			if f.fence.ConsumerID != "dev-plane.run.run-1" || f.fence.HolderID != placementHolder("run-1", token) || !strings.Contains(raw, f.fence.HolderID) || strings.Contains(raw, token) || !strings.Contains(raw, "existing") {
				t.Fatalf("receipt not bound to lease or existing admission lost: %s", raw)
			}
			_, err := db.Exec("UPDATE agent_runs SET status='completed' WHERE id='run-1'")
			return err
		})
	})
	if err != nil || calls != 1 {
		t.Fatalf("execute calls=%d error=%v", calls, err)
	}
	want := []string{acquireSubject, validateSubject, validateSubject}
	if strings.Join(f.requested, ",") != strings.Join(want, ",") {
		t.Fatalf("broker requests %v want %v", f.requested, want)
	}
}
func TestCanonicalPlacementRejectsMismatchedResponse(t *testing.T) {
	for name, mutate := range map[string]func(*placementReservation){
		"provider": func(r *placementReservation) { r.ProviderID = "other" },
		"holder":   func(r *placementReservation) { r.HolderID = "other" },
		"resource": func(r *placementReservation) { r.Request.Resources["MEMORY_MB"]++ },
		"class":    func(r *placementReservation) { r.Request.RequiredTraits = nil },
		"consumer": func(r *placementReservation) { r.Request.ConsumerID = "other" },
		"scope":    func(r *placementReservation) { r.Request.Scope.Cell = "other" },
		"expired":  func(r *placementReservation) { r.ExpiresAtMS = 1 },
		"epoch":    func(r *placementReservation) { r.Epoch = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			f := &placementFixture{t: t, mutate: mutate}
			gate := &CanonicalRunPlacement{requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
			if _, err := gate.acquire(context.Background(), gate.request("run-1", "fixture-token"), nil); err == nil {
				t.Fatal("mismatched reply accepted")
			}
		})
	}
}
func TestCanonicalPlacementRejectsNewTenureAndDeniedValidation(t *testing.T) {
	f := &placementFixture{t: t}
	gate := &CanonicalRunPlacement{requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
	req := gate.request("run-1", "fixture-token")
	r, err := gate.acquire(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	prev := r.fence()
	f.mutate = func(r *placementReservation) { r.Epoch = 2; r.ReservationID = r.Request.ConsumerID + "@2" }
	if _, err := gate.acquire(context.Background(), req, &prev); err == nil {
		t.Fatal("renewal silently accepted new epoch")
	}
	f.mutate = nil
	f.denied = true
	if _, err := gate.acquire(context.Background(), req, nil); err == nil {
		t.Fatal("denied canonical validation accepted")
	}
}
func TestCanonicalPlacementRejectsForeignDatabaseLeaseEvenWithValidFixtureReply(t *testing.T) {
	db := placementDB(t)
	manager := NewRunLeaseManager(db, nil)
	if err := manager.Acquire(context.Background(), "run-1", "actual", time.Now(), time.Minute); err != nil {
		t.Fatal(err)
	}
	f := &placementFixture{t: t}
	gate := &CanonicalRunPlacement{db: db, requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
	called := false
	ctx := context.WithValue(context.Background(), runLeaseTokenKey{}, "foreign")
	err := gate.Execute(ctx, "run-1", func(context.Context) error { called = true; return nil })
	if err == nil || called || len(f.requested) != 0 {
		t.Fatal("foreign database execution lease admitted or requested capacity")
	}
}

func TestCanonicalPlacementRenewsByExactFenceWithoutAcquiringAgain(t *testing.T) {
	f := &placementFixture{t: t}
	gate := &CanonicalRunPlacement{requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
	req := gate.request("run-1", "fixture-token")
	r, err := gate.acquire(context.Background(), req, nil)
	if err != nil {
		t.Fatal(err)
	}
	prev := r.fence()
	renewed, err := gate.acquire(context.Background(), req, &prev)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.fence() != prev || strings.Join(f.requested, ",") != strings.Join([]string{acquireSubject, validateSubject, renewSubject, validateSubject}, ",") {
		t.Fatalf("unexpected renewal wire calls: %v", f.requested)
	}
}
