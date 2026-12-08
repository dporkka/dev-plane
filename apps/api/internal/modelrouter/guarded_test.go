package modelrouter

import (
	"context"
	"errors"
	"testing"
)

type boundedFixture struct {
	mockProvider
	bound int64
	calls int
}

func (p *boundedFixture) MaxAttemptCostMicrousd(CallRequest) (int64, error) { return p.bound, nil }
func (p *boundedFixture) Call(ctx context.Context, r CallRequest) (*CallResult, error) {
	p.calls++
	return p.mockProvider.Call(ctx, r)
}

type attemptFixture struct {
	remaining int64
	reserved  []string
	recorded  []string
	recordErr error
}

func (a *attemptFixture) Reserve(_ context.Context, provider, model string, cost int64) (string, error) {
	if cost <= 0 || cost > a.remaining {
		return "", errors.New("denied")
	}
	a.remaining -= cost
	id := provider + "/" + model
	a.reserved = append(a.reserved, id)
	return id, nil
}
func (a *attemptFixture) Record(_ context.Context, id, outcome string) error {
	a.recorded = append(a.recorded, id+":"+outcome)
	return a.recordErr
}
func guardedFixture() (*boundedFixture, *boundedFixture, *Router) {
	first := &boundedFixture{mockProvider: mockProvider{name: "openai", available: true, models: []ModelInfo{codingModel("primary", "openai", 10)}, callErr: errors.New("ambiguous transport failure")}, bound: 10}
	second := &boundedFixture{mockProvider: mockProvider{name: "bifrost", available: true, models: []ModelInfo{codingModel("fallback", "bifrost", 8)}}, bound: 10}
	return first, second, NewRouter(nil, first, second)
}
func TestGuardedRouteRequiresAuthorityAndReservesEveryAttempt(t *testing.T) {
	a, b, r := guardedFixture()
	req := CallRequest{TaskType: TaskTypeCode, Difficulty: DifficultyMedium, ContextSize: 100}
	if _, e := r.RouteCallGuarded(context.Background(), req, nil); e == nil || a.calls+b.calls != 0 {
		t.Fatal("missing authority reached provider")
	}
	ledger := &attemptFixture{remaining: 0}
	if _, e := r.RouteCallGuarded(context.Background(), req, ledger); e == nil || a.calls+b.calls != 0 {
		t.Fatal("zero authority reached provider")
	}
	ledger = &attemptFixture{remaining: 10}
	if _, e := r.RouteCallGuarded(context.Background(), req, ledger); e == nil || a.calls != 1 || b.calls != 0 || len(ledger.recorded) != 1 || ledger.recorded[0] != "openai/primary:unknown" {
		t.Fatal("fallback bypassed reservation", e, ledger)
	}
	a, b, r = guardedFixture()
	ledger = &attemptFixture{remaining: 20}
	if _, e := r.RouteCallGuarded(context.Background(), req, ledger); e != nil || a.calls != 1 || b.calls != 1 || ledger.remaining != 0 || len(ledger.recorded) != 2 || ledger.recorded[1] != "bifrost/fallback:succeeded" {
		t.Fatal("per-attempt accounting failed", e, ledger)
	}
}
func TestGuardedRouteStopsWhenAccountingFails(t *testing.T) {
	a, b, r := guardedFixture()
	ledger := &attemptFixture{remaining: 20, recordErr: errors.New("storage unavailable")}
	if _, e := r.RouteCallGuarded(context.Background(), CallRequest{TaskType: TaskTypeCode}, ledger); e == nil || a.calls != 1 || b.calls != 0 {
		t.Fatal("accounting failure allowed fallback", e)
	}
}
func TestGuardedRouteRejectsUnqualifiedProviderAndNonpositiveBound(t *testing.T) {
	p := &mockProvider{name: "openai", available: true, models: []ModelInfo{codingModel("primary", "openai", 10)}}
	ledger := &attemptFixture{remaining: 100}
	if _, e := NewRouter(nil, p).RouteCallGuarded(context.Background(), CallRequest{TaskType: TaskTypeCode}, ledger); e == nil || p.lastReq.PreferredModel != "" || len(ledger.reserved) != 0 {
		t.Fatal("unbounded provider allowed")
	}
	a, b, r := guardedFixture()
	a.bound = 0
	if _, e := r.RouteCallGuarded(context.Background(), CallRequest{TaskType: TaskTypeCode}, ledger); e == nil || a.calls+b.calls != 0 {
		t.Fatal("zero quote authorized a provider")
	}
}
