package handlers

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/runtimes"
	"github.com/nats-io/nats.go"
)

// CanonicalPlacementConfig is an operator-set, conservative per-run ceiling.
// It must represent a dedicated build executor's actual admitted cgroup and
// disk budget, not host capacity. The existing local scheduler still runs.
type CanonicalPlacementConfig struct {
	NodeID   string `json:"node_id"`
	Region   string `json:"region"`
	Cell     string `json:"cell"`
	VCPU     uint64 `json:"vcpu"`
	MemoryMB uint64 `json:"memory_mb"`
	DiskGB   uint64 `json:"disk_gb"`
}

func (c CanonicalPlacementConfig) valid() bool {
	return c.NodeID != "" && !strings.ContainsAny(c.NodeID, ".*> \t\r\n") && strings.TrimSpace(c.Region) != "" && strings.TrimSpace(c.Cell) != "" &&
		c.VCPU > 0 && c.MemoryMB > 0 && c.DiskGB > 0
}

type canonicalRequester interface {
	RequestWithContext(context.Context, string, []byte) (*nats.Msg, error)
}

type placementScope struct {
	Region string `json:"region"`
	Cell   string `json:"cell"`
}
type placementRequest struct {
	ConsumerID      string            `json:"consumer_id"`
	Resources       map[string]uint64 `json:"resources"`
	RequiredTraits  []string          `json:"required_traits"`
	ForbiddenTraits []string          `json:"forbidden_traits"`
	Scope           placementScope    `json:"scope"`
	ProviderKind    string            `json:"provider_kind"`
}
type reservationFence struct {
	ReservationID string `json:"reservation_id"`
	ConsumerID    string `json:"consumer_id"`
	ProviderID    string `json:"provider_id"`
	HolderID      string `json:"holder_id"`
	Epoch         uint64 `json:"epoch"`
}
type placementReservation struct {
	ReservationID      string            `json:"reservation_id"`
	ProviderID         string            `json:"provider_id"`
	HolderID           string            `json:"holder_id"`
	Epoch              uint64            `json:"epoch"`
	ExpiresAtMS        uint64            `json:"expires_at_ms"`
	ProviderGeneration uint64            `json:"provider_generation"`
	SourceProviderID   *string           `json:"source_provider_id"`
	SourceFence        *reservationFence `json:"source_fence"`
	Request            placementRequest  `json:"request"`
}

func (r placementReservation) fence() reservationFence {
	return reservationFence{r.ReservationID, r.Request.ConsumerID, r.ProviderID, r.HolderID, r.Epoch}
}

type reservationAcquire struct {
	Request  placementRequest `json:"request"`
	HolderID string           `json:"holder_id"`
	TTLMS    uint64           `json:"ttl_ms"`
}
type acquireResponse struct {
	Reservation *placementReservation `json:"reservation"`
	Error       *string               `json:"error"`
}
type reservationCheck struct {
	Fence reservationFence `json:"fence"`
}
type reservationRenew struct {
	Fence reservationFence `json:"fence"`
	TTLMS uint64           `json:"ttl_ms"`
}
type checkResponse struct {
	Valid bool    `json:"valid"`
	Error *string `json:"error"`
}

const (
	acquireSubject       = "nlc.placement.reservation.acquire"
	validateSubject      = "nlc.placement.reservation.validate"
	renewSubject         = "nlc.placement.reservation.renew"
	placementTTL         = 90 * time.Second
	placementRenewEvery  = 20 * time.Second
	placementCallTimeout = 5 * time.Second
)

// The lease token stays in the database and this process. A domain-separated
// digest binds the canonical holder to the exact run execution tenure.
type runLeaseTokenKey struct{}

func placementHolder(runID, token string) string {
	h := sha256.Sum256([]byte("dev-plane/placement-holder/v1\x00" + runID + "\x00" + token))
	return hex.EncodeToString(h[:])
}

// A reservation by itself does not reserve capacity after expiry. Only the
// existing placement authority and trusted host retirement path may implement
// this lifecycle; executor returns and caller-provided status cannot prove it.
type canonicalExecutionCustody interface {
	PinBeforeLaunch(context.Context, canonicalCustodyBinding) error
	VerifyAndRetire(context.Context, canonicalCustodyBinding) error
}

type canonicalCustodyBinding struct {
	RunID, WorkspaceID string
	Fence              reservationFence
}

var ErrCanonicalCustodyUnavailable = errors.New("canonical placement requires verified launch and retirement custody")

type CanonicalRunPlacement struct {
	db        *sql.DB
	requester canonicalRequester
	config    CanonicalPlacementConfig
	custody   canonicalExecutionCustody
}

func NewCanonicalRunPlacement(db *sql.DB, nc *nats.Conn, config CanonicalPlacementConfig) (*CanonicalRunPlacement, error) {
	if db == nil || nc == nil || !config.valid() {
		return nil, errors.New("canonical placement requires database, trusted broker connection and explicit capacity")
	}
	return &CanonicalRunPlacement{db: db, requester: nc, config: config}, nil
}
func (p *CanonicalRunPlacement) request(runID, token string) reservationAcquire {
	return reservationAcquire{
		Request: placementRequest{ConsumerID: "dev-plane.run." + runID, Resources: map[string]uint64{"VCPU": p.config.VCPU, "MEMORY_MB": p.config.MemoryMB, "DISK_GB": p.config.DiskGB},
			RequiredTraits: []string{"workload.build-only"}, ForbiddenTraits: []string{}, Scope: placementScope{p.config.Region, p.config.Cell}, ProviderKind: "node"},
		HolderID: placementHolder(runID, token), TTLMS: uint64(placementTTL.Milliseconds()),
	}
}

func (p *CanonicalRunPlacement) rpc(ctx context.Context, subject string, request, response any) error {
	ctx, cancel := context.WithTimeout(ctx, placementCallTimeout)
	defer cancel()
	payload, err := json.Marshal(request)
	if err != nil {
		return err
	}
	msg, err := p.requester.RequestWithContext(ctx, subject, payload)
	if err != nil {
		return fmt.Errorf("canonical placement request failed: %w", err)
	}
	if msg == nil {
		return errors.New("canonical placement empty reply")
	}
	if err := json.Unmarshal(msg.Data, response); err != nil {
		return fmt.Errorf("canonical placement malformed reply: %w", err)
	}
	return nil
}

// An acquisition reply is not an authority receipt until the exact request,
// local provider, tenure and current controller fence have all been checked.
func (p *CanonicalRunPlacement) acquire(ctx context.Context, req reservationAcquire, previous *reservationFence) (placementReservation, error) {
	var response acquireResponse
	if previous == nil {
		if err := p.rpc(ctx, acquireSubject, req, &response); err != nil {
			return placementReservation{}, err
		}
	} else {
		// Renewal is fence-only. An acquire retry after expiry could instead
		// allocate a new tenure before we detect the changed epoch.
		if err := p.rpc(ctx, renewSubject, reservationRenew{*previous, req.TTLMS}, &response); err != nil {
			return placementReservation{}, err
		}
	}
	if response.Error != nil || response.Reservation == nil {
		return placementReservation{}, errors.New("canonical placement denied or missing reservation")
	}
	r := *response.Reservation
	now := time.Now().UnixMilli()
	if r.ReservationID != fmt.Sprintf("%s@%d", req.Request.ConsumerID, r.Epoch) || r.Epoch == 0 || r.ProviderGeneration == 0 ||
		r.ProviderID != p.config.NodeID || r.HolderID != req.HolderID || r.Request.ConsumerID != req.Request.ConsumerID ||
		r.Request.ProviderKind != "node" || r.Request.Scope != req.Request.Scope ||
		!maps.Equal(r.Request.Resources, req.Request.Resources) ||
		len(r.Request.RequiredTraits) != 1 || r.Request.RequiredTraits[0] != "workload.build-only" ||
		len(r.Request.ForbiddenTraits) != 0 || r.SourceProviderID != nil || r.SourceFence != nil ||
		r.ExpiresAtMS <= uint64(now+placementCallTimeout.Milliseconds()) ||
		r.ExpiresAtMS > uint64(now+placementTTL.Milliseconds()+placementCallTimeout.Milliseconds()) {
		return placementReservation{}, errors.New("canonical placement reply did not match exact execution request")
	}
	if previous != nil && r.fence() != *previous {
		return placementReservation{}, errors.New("canonical placement tenure changed during renewal")
	}
	if err := p.validate(ctx, r.fence()); err != nil {
		return placementReservation{}, err
	}
	return r, nil
}
func (p *CanonicalRunPlacement) validate(ctx context.Context, f reservationFence) error {
	var response checkResponse
	if err := p.rpc(ctx, validateSubject, reservationCheck{f}, &response); err != nil {
		return err
	}
	if !response.Valid || response.Error != nil {
		return errors.New("canonical placement reservation no longer valid")
	}
	return nil
}

func (p *CanonicalRunPlacement) record(ctx context.Context, runID, token string, r placementReservation) error {
	now := time.Now().UTC()
	var raw []byte
	err := p.db.QueryRowContext(ctx, `SELECT COALESCE(metadata,'{}') FROM agent_runs
 WHERE id=$1 AND execution_lease_token=$2 AND execution_lease_expires_at>$3
 AND recovery_review_required_at IS NULL AND status IN ('queued','admitting')`, runID, token, now).Scan(&raw)
	if err != nil {
		return fmt.Errorf("load fenced run for canonical placement receipt: %w", err)
	}
	var metadata map[string]json.RawMessage
	if err := json.Unmarshal(raw, &metadata); err != nil || metadata == nil {
		return errors.New("invalid run metadata for placement receipt")
	}
	// Keep all previous acquisition evidence; history is not a reusable grant.
	var history []json.RawMessage
	if v := metadata["canonical_placement_receipts"]; v != nil {
		if err := json.Unmarshal(v, &history); err != nil {
			return err
		}
	}
	receipt, err := json.Marshal(struct {
		Reservation  placementReservation `json:"reservation"`
		ObservedAtMS int64                `json:"observed_at_ms"`
	}{r, now.UnixMilli()})
	if err != nil {
		return err
	}
	history = append(history, receipt)
	metadata["canonical_placement_receipts"], err = json.Marshal(history)
	if err != nil {
		return err
	}
	updated, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	result, err := p.db.ExecContext(ctx, `UPDATE agent_runs SET metadata=$1
 WHERE id=$2 AND execution_lease_token=$3 AND execution_lease_expires_at>$4
 AND recovery_review_required_at IS NULL AND status IN ('queued','admitting')
 AND COALESCE(metadata,'{}')=$5`, string(updated), runID, token, time.Now().UTC(), string(raw))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("run execution lease or metadata changed before receipt persistence")
	}
	return nil
}

func (p *CanonicalRunPlacement) requireOwnedRun(ctx context.Context, runID, token string) (string, error) {
	var workspaceID string
	if err := p.db.QueryRowContext(ctx, `SELECT w.id FROM agent_runs ar JOIN workspaces w ON w.id=ar.workspace_id
 WHERE ar.id=$1 AND ar.execution_lease_token=$2 AND ar.execution_lease_expires_at>$3
 AND ar.recovery_review_required_at IS NULL AND ar.status IN ('queued','admitting')
 AND w.runtime_provider='local' AND w.deleted_at IS NULL`, runID, token, time.Now().UTC()).Scan(&workspaceID); err != nil {
		return "", fmt.Errorf("owned local workspace unavailable before placement launch: %w", err)
	}
	if workspaceID == "" {
		return "", errors.New("missing local workspace identity")
	}
	return workspaceID, ctx.Err()
}

// Two sequential RPCs may each take placementCallTimeout. Keep additional
// headroom, and never renew or launch against an already unsafe tenure.
const placementRenewMargin = 2*placementCallTimeout + 2*time.Second

func placementRenewDelay(now time.Time, expiresAtMS uint64) (time.Duration, error) {
	if expiresAtMS > uint64(1<<63-1) {
		return 0, errors.New("invalid reservation expiry")
	}
	remaining := time.UnixMilli(int64(expiresAtMS)).Sub(now)
	if remaining <= placementRenewMargin {
		return 0, errors.New("insufficient placement reservation lifetime")
	}
	return min(placementRenewEvery, remaining-placementRenewMargin), nil
}

// Execute is only called within RunLeaseManager's owned context. It never
// trusts pre-existing metadata as authority and never starts work on another
// provider. Uncertain/failed work retains the lease for existing recovery
// review; expiry is not evidence that an executor has stopped.
func (p *CanonicalRunPlacement) Execute(ctx context.Context, runID string, execute func(context.Context) error) error {
	token, _ := ctx.Value(runLeaseTokenKey{}).(string)
	if p == nil || p.requester == nil || p.db == nil || !p.config.valid() || runID == "" || token == "" || execute == nil {
		return errors.New("canonical placement requires an owned execution lease")
	}
	if p.custody == nil {
		return ErrCanonicalCustodyUnavailable
	}
	workspaceID, err := p.requireOwnedRun(ctx, runID, token)
	if err != nil {
		return err
	}
	req := p.request(runID, token)
	r, err := p.acquire(ctx, req, nil)
	if err != nil {
		return err
	}
	if err := p.record(ctx, runID, token, r); err != nil {
		return err
	}
	f := r.fence()
	// Revalidate after durable receipt write, immediately before launching.
	if err := p.validate(ctx, f); err != nil {
		return err
	}
	currentWorkspace, err := p.requireOwnedRun(ctx, runID, token)
	if err != nil {
		return err
	}
	if currentWorkspace != workspaceID {
		return errors.New("local workspace changed during placement admission")
	}
	binding := canonicalCustodyBinding{RunID: runID, WorkspaceID: workspaceID, Fence: f}
	if _, err := placementRenewDelay(time.Now(), r.ExpiresAtMS); err != nil {
		return err
	}
	pinCtx, stopPin := context.WithTimeout(ctx, placementCallTimeout)
	pinErr := p.custody.PinBeforeLaunch(pinCtx, binding)
	pinContextErr := pinCtx.Err()
	stopPin()
	if err := errors.Join(pinErr, pinContextErr); err != nil {
		// If custody is uncertain, do not launch or try to clear the pin.
		return fmt.Errorf("canonical durable launch pin not confirmed: %w", err)
	}
	currentWorkspace, err = p.requireOwnedRun(ctx, runID, token)
	if err != nil {
		return err
	}
	if currentWorkspace != workspaceID {
		return errors.New("local workspace changed while committing the durable launch pin")
	}
	delay, err := placementRenewDelay(time.Now(), r.ExpiresAtMS)
	if err != nil {
		return err
	}
	ctx = runtimes.WithLocalWorkspaceAdmission(ctx, runID, workspaceID)
	runCtx, cancel := context.WithCancel(context.WithValue(ctx, boundPlacementKey{}, boundPlacementContext{owner: p, fence: f}))
	defer cancel()
	done := make(chan error, 1)
	go func() {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		expiry := r.ExpiresAtMS
		for {
			select {
			case <-runCtx.Done():
				done <- nil
				return
			case <-timer.C:
				// Bound both renewal and validation by the old authoritative
				// expiry, even if the broker returns a successor response late.
				deadline := time.UnixMilli(int64(expiry)).Add(-time.Second)
				if !time.Now().Before(deadline) {
					cancel()
					done <- errors.New("placement renewal deadline elapsed")
					return
				}
				renewCtx, stop := context.WithDeadline(runCtx, deadline)
				renewed, err := p.acquire(renewCtx, req, &f)
				expired := renewCtx.Err()
				stop()
				if err == nil {
					err = expired
				}
				if err != nil {
					cancel()
					done <- err
					return
				}
				expiry = renewed.ExpiresAtMS
				next, err := placementRenewDelay(time.Now(), expiry)
				if err != nil {
					cancel()
					done <- err
					return
				}
				timer.Reset(next)
			}
		}
	}()
	executionErr := execute(runCtx)
	if executionErr == nil && runCtx.Err() != nil {
		executionErr = runCtx.Err()
	}
	cancel()
	renewErr := <-done
	if executionErr != nil || renewErr != nil {
		return errors.Join(executionErr, renewErr)
	}
	// The callback returning only makes this eligible for verification. The
	// retirement authority must close further launches, establish that the exact
	// pinned workload is quiescent and settle its fence. Never issue an ordinary
	// release RPC or treat expiry as evidence that the worker stopped.
	cleanup, stop := context.WithTimeout(context.Background(), placementCallTimeout)
	defer stop()
	if err := p.custody.VerifyAndRetire(cleanup, binding); err != nil {
		return fmt.Errorf("canonical retirement not confirmed; reconciliation required: %w", err)
	}
	if err := cleanup.Err(); err != nil {
		return fmt.Errorf("canonical retirement outcome uncertain; reconciliation required: %w", err)
	}
	return nil
}
