package modelrouter

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"
)

// AttemptAuthority is a trusted, server-side reservation/accounting boundary.
// A successful Reserve must durably consume a fresh, single-use reservation.
// Record must not release the reservation on ambiguous transport failures.
type AttemptAuthority interface {
	Reserve(ctx context.Context, provider, model string, maxMicrousd int64) (string, error)
	Record(ctx context.Context, attemptID, outcome string) error
}

// BoundedProvider is an opt-in capability of an independently qualified adapter.
// The quote is a conservative upper bound in integer USD microunits for the
// exact request, including any internal retries, output and gateway rerouting.
// Quoting MUST be local and side-effect free. Call MUST enforce that bound.
// No existing live adapter qualifies merely by exposing its list price.
type BoundedProvider interface {
	Provider
	MaxAttemptCostMicrousd(CallRequest) (int64, error)
}

func missingAuthority(a AttemptAuthority) bool {
	if a == nil {
		return true
	}
	v := reflect.ValueOf(a)
	switch v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.Interface:
		return v.IsNil()
	}
	return false
}

// RouteCallGuarded is intentionally separate from legacy execution. Every
// attempted provider (including fallbacks) must reserve before calling. An
// authority, quote or accounting failure is terminal, never a fallback signal.
func (r *Router) RouteCallGuarded(ctx context.Context, req CallRequest, a AttemptAuthority) (*CallResult, error) {
	if missingAuthority(a) {
		return nil, errors.New("explicit attempt authority required")
	}
	return r.routeCall(ctx, req, func(ctx context.Context, p Provider, request CallRequest) (*CallResult, error, bool) {
		if err := ctx.Err(); err != nil {
			return nil, err, false
		}
		bounded, ok := p.(BoundedProvider)
		if !ok {
			return nil, errors.New("provider has no qualified cost bound"), false
		}
		bound, err := bounded.MaxAttemptCostMicrousd(request)
		if err != nil || bound <= 0 {
			return nil, errors.New("positive enforceable attempt bound required"), false
		}
		id, err := a.Reserve(ctx, p.Name(), request.PreferredModel, bound)
		if err != nil || id == "" {
			return nil, errors.New("provider attempt reservation denied"), false
		}
		var result *CallResult
		if err = ctx.Err(); err == nil {
			result, err = bounded.Call(ctx, request)
		}
		outcome := "succeeded"
		if err != nil || result == nil {
			outcome = "unknown"
		}
		// Account even after caller cancellation. Unknown outcomes conservatively
		// retain the complete reservation. Failure to account stops all fallback.
		recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if e := a.Record(recordCtx, id, outcome); e != nil {
			return nil, fmt.Errorf("record provider attempt: %w", e), false
		}
		if err != nil {
			return nil, err, ctx.Err() == nil
		}
		if result == nil {
			return nil, errors.New("missing provider result"), false
		}
		return result, nil, false
	})
}
