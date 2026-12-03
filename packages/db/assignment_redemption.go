package db

import (
	"context"
	"errors"
	"strings"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

// TrustedDispatchAssignment is populated only by a controller-owned resolver.
// The signed CI receipt attests assignment, not the command or application
// run. The resolver must independently establish that mapping, including the
// current attempt, worker identity, trusted signer, command and live lease.
// Never deserialize this structure from the worker's redemption request.
type TrustedDispatchAssignment struct {
	WorkerID, ReservationID                                                 string
	Generation                                                              uint64
	CommandSHA256, RunID, OrganizationID, RepositoryID, LeaseToken, HeadSHA string
	ExpiresAt                                                               time.Time
	Policy                                                                  rp.RemoteCIPolicy
	Receipt                                                                 rp.RemoteCIReceipt
}
type DispatchAssignmentResolver interface {
	ResolveDispatchAssignment(context.Context, string, string) (TrustedDispatchAssignment, error)
}
type AtomicDispatchOwner interface {
	RedeemAndBindArtifactDispatchRun(context.Context, string, string, uint64, string, string, string, string, string) error
}
type AssignmentRedemption struct {
	store    AtomicDispatchOwner
	resolver DispatchAssignmentResolver
}

func NewAssignmentRedemption(store AtomicDispatchOwner, resolver DispatchAssignmentResolver) *AssignmentRedemption {
	return &AssignmentRedemption{store, resolver}
}

var _ WorkerDispatchRedeemer = (*AssignmentRedemption)(nil)

// RedeemBoundDispatch plugs into the existing mTLS handler. There is no
// fallback to unbound redemption. The resolver's snapshot is not a durable
// scheduler revocation fence: deployment requires authoritative assignment
// issuance and transactional revocation semantics.
func (a *AssignmentRedemption) RedeemBoundDispatch(ctx context.Context, worker, reservation string, generation uint64, digest string) error {
	deny := errors.New("trusted dispatch assignment unavailable")
	if a == nil || a.store == nil || a.resolver == nil || ctx.Err() != nil || worker == "" || reservation == "" || generation == 0 || !commandDigestValid(digest) {
		return deny
	}
	x, e := a.resolver.ResolveDispatchAssignment(ctx, worker, reservation)
	if e != nil || ctx.Err() != nil {
		return deny
	}
	if e = validateTrustedDispatchAssignment(x, worker, reservation, generation, digest, time.Now().UTC()); e != nil {
		return e
	}
	return a.store.RedeemAndBindArtifactDispatchRun(ctx, worker, reservation, generation, digest, x.RunID, x.OrganizationID, x.RepositoryID, x.LeaseToken)
}

func validateTrustedDispatchAssignment(x TrustedDispatchAssignment, worker, reservation string, generation uint64, digest string, now time.Time) error {
	deny := errors.New("trusted dispatch assignment unavailable")
	if worker == "" || reservation == "" || generation == 0 || !commandDigestValid(digest) {
		return deny
	}
	if x.WorkerID != worker || x.ReservationID != reservation || x.Generation != generation || x.CommandSHA256 != digest || !x.ExpiresAt.After(now) || x.ExpiresAt.After(now.Add(5*time.Minute)) {
		return deny
	}
	for _, s := range []string{x.RunID, x.OrganizationID, x.RepositoryID, x.LeaseToken, x.Policy.PipelineID, x.Policy.RunID, x.Policy.JobID, x.Policy.AttemptID, x.HeadSHA} {
		if s == "" || strings.TrimSpace(s) != s {
			return deny
		}
	}
	if x.Policy.Provider != "woodpecker" || x.Receipt.VerifyObservation(x.Policy) != nil {
		return deny
	}
	r := x.Receipt.Record
	if r.State != rp.CIStateAssigned || r.WorkerID != worker || r.HeadSHA != x.HeadSHA || r.PipelineID != x.Policy.PipelineID || r.RunID != x.Policy.RunID || r.JobID != x.Policy.JobID || r.AttemptID != x.Policy.AttemptID || r.AssignedAt.After(now) || r.AssignedAt.Before(now.Add(-5*time.Minute)) {
		return deny
	}
	return nil
}
