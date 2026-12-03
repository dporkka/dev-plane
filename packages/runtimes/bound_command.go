package runtimes

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

// BoundCommandScope binds a single direct command to controller-assigned
// repository, session, run, worker, reservation and placement tenure.
type BoundCommandScope struct {
	WorkerID, ReservationID                     string
	Generation                                  uint64
	RunID, RepositoryID, SessionID, PlacementID string
	PlacementEpoch                              uint64
	HolderSHA256                                string
}

// BoundCommandGate is implemented by trusted worker wiring. Check must verify
// the live local execution lease and canonical placement; Redeem must call
// the authenticated controller once. Never trust a workload-supplied gate.
type BoundCommandGate interface {
	Check(context.Context, BoundCommandScope) error
	Redeem(context.Context, BoundCommandScope, string) error
}

func validBoundString(s string) bool {
	return s != "" && len(s) <= 256 && utf8.ValidString(s) && !strings.ContainsRune(s, 0) && strings.TrimSpace(s) == s
}
func validBoundDigest(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && s == strings.ToLower(s)
}

// BoundCommandDigest hashes the explicit request, not inherited host state,
// executable bytes or an entire dynamic agent run. First pilot is root-of-
// workspace, argv-only, no environment overrides, explicit timeout.
func BoundCommandDigest(s BoundCommandScope, c Command) (string, error) {
	for _, v := range []string{s.WorkerID, s.ReservationID, s.RunID, s.RepositoryID, s.SessionID, s.PlacementID} {
		if !validBoundString(v) {
			return "", errors.New("invalid command scope")
		}
	}
	if s.Generation == 0 || s.PlacementEpoch == 0 || !validBoundDigest(s.HolderSHA256) || c.UnsafeShell || c.Command != "" || c.Dir != "" || len(c.Env) != 0 || c.Timeout <= 0 || len(c.Args) == 0 {
		return "", errors.New("unsupported bound command")
	}
	if e := ValidateCommandArgs(c.Args); e != nil {
		return "", errors.New("invalid bound argv")
	}
	for _, v := range c.Args {
		if !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
			return "", errors.New("invalid bound argv encoding")
		}
	}
	raw, e := json.Marshal(struct {
		Scope     BoundCommandScope
		Args      []string
		TimeoutNS int64
	}{s, c.Args, int64(c.Timeout)})
	if e != nil {
		return "", e
	}
	h := sha256.Sum256(append([]byte("dev-plane/bound-local-command/v1\x00"), raw...))
	return hex.EncodeToString(h[:]), nil
}

// ExecuteBoundCommand is an opt-in local provider entrypoint. The expected
// digest must come from a trusted controller reservation. Any ambiguous
// redemption denies execution; no automatic retry or completion follows.
func (p *LocalProvider) ExecuteBoundCommand(ctx context.Context, s BoundCommandScope, c Command, expected string, g BoundCommandGate) (*CommandResult, error) {
	if p == nil || g == nil || ctx.Err() != nil {
		return nil, errors.New("bound execution unavailable")
	}
	c.Args = append([]string(nil), c.Args...)
	digest, e := BoundCommandDigest(s, c)
	if e != nil || !validBoundDigest(expected) || subtle.ConstantTimeCompare([]byte(digest), []byte(expected)) != 1 {
		return nil, errors.New("bound command mismatch")
	}
	p.mu.RLock()
	sess, ok := p.sessions[s.SessionID]
	matched := ok && sess.workspaceID == s.RepositoryID && (sess.status == "ready" || sess.status == "running")
	p.mu.RUnlock()
	if !matched {
		return nil, errors.New("bound workspace unavailable")
	}
	if e = g.Check(ctx, s); e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	if e = g.Redeem(ctx, s, digest); e != nil {
		return nil, e
	}
	if e = g.Check(ctx, s); e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	return p.ExecuteCommand(ctx, s.SessionID, c)
}
