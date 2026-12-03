package db

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

type assignmentStoreProbe struct {
	calls                 int
	run, org, repo, lease string
}

func (p *assignmentStoreProbe) RedeemAndBindArtifactDispatchRun(_ context.Context, _ string, _ string, _ uint64, _ string, run, org, repo, lease string) error {
	p.calls++
	p.run = run
	p.org = org
	p.repo = repo
	p.lease = lease
	return nil
}

type assignmentFixtureResolver struct {
	a   TrustedDispatchAssignment
	err error
}

func (f assignmentFixtureResolver) ResolveDispatchAssignment(context.Context, string, string) (TrustedDispatchAssignment, error) {
	return f.a, f.err
}

func signedAssignmentFixture(t *testing.T) (TrustedDispatchAssignment, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().UTC()
	r := rp.RemoteCIRecord{Version: 1, Provider: "woodpecker", Repository: "fixture/repo", HeadSHA: strings.Repeat("c", 40), DefinitionSHA256: strings.Repeat("d", 64), PipelineID: "pipe", RunID: "ci-run", JobID: "job", AttemptID: "attempt", WorkerID: "worker", State: rp.CIStateAssigned, QueuedAt: now.Add(-time.Second), AssignedAt: now}
	receipt, e := rp.SignRemoteCIReceipt(r, "fixture", priv)
	if e != nil {
		t.Fatal(e)
	}
	return TrustedDispatchAssignment{WorkerID: "worker", ReservationID: "reservation", Generation: 2, CommandSHA256: strings.Repeat("a", 64), RunID: "app-run", OrganizationID: "org", RepositoryID: "repo", LeaseToken: "lease", HeadSHA: r.HeadSHA, ExpiresAt: now.Add(time.Minute), Policy: rp.RemoteCIPolicy{Provider: r.Provider, Repository: r.Repository, DefinitionSHA256: r.DefinitionSHA256, SignerKeyID: "fixture", PublicKey: pub, PipelineID: r.PipelineID, RunID: r.RunID, JobID: r.JobID, AttemptID: r.AttemptID}, Receipt: receipt}, priv
}
func TestAssignmentRedemptionGate(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		mutate                      func(*TrustedDispatchAssignment, ed25519.PrivateKey)
		worker, reservation, digest string
		generation                  uint64
		resolveErr                  error
		ok                          bool
	}{
		{"valid", nil, "worker", "reservation", strings.Repeat("a", 64), 2, nil, true},
		{"wrong worker", nil, "other", "reservation", strings.Repeat("a", 64), 2, nil, false},
		{"wrong reservation", nil, "worker", "other", strings.Repeat("a", 64), 2, nil, false},
		{"wrong digest", nil, "worker", "reservation", strings.Repeat("b", 64), 2, nil, false},
		{"wrong generation", nil, "worker", "reservation", strings.Repeat("a", 64), 3, nil, false},
		{"resolver failed", nil, "worker", "reservation", strings.Repeat("a", 64), 2, errors.New("unavailable"), false},
		{"expired", func(a *TrustedDispatchAssignment, _ ed25519.PrivateKey) { a.ExpiresAt = time.Now().Add(-time.Second) }, "worker", "reservation", strings.Repeat("a", 64), 2, nil, false},
		{"bad signature", func(a *TrustedDispatchAssignment, _ ed25519.PrivateKey) { a.Receipt.Signature = "invalid" }, "worker", "reservation", strings.Repeat("a", 64), 2, nil, false},
		{"wrong attempt pin", func(a *TrustedDispatchAssignment, _ ed25519.PrivateKey) { a.Policy.AttemptID = "other" }, "worker", "reservation", strings.Repeat("a", 64), 2, nil, false},
		{"missing attempt pin", func(a *TrustedDispatchAssignment, _ ed25519.PrivateKey) { a.Policy.AttemptID = "" }, "worker", "reservation", strings.Repeat("a", 64), 2, nil, false},
		{"wrong head", func(a *TrustedDispatchAssignment, _ ed25519.PrivateKey) { a.HeadSHA = strings.Repeat("f", 40) }, "worker", "reservation", strings.Repeat("a", 64), 2, nil, false},
		{"wrong signed worker", func(a *TrustedDispatchAssignment, k ed25519.PrivateKey) {
			r := a.Receipt.Record
			r.WorkerID = "other"
			a.Receipt, _ = rp.SignRemoteCIReceipt(r, "fixture", k)
		}, "worker", "reservation", strings.Repeat("a", 64), 2, nil, false},
		{"running not assigned", func(a *TrustedDispatchAssignment, k ed25519.PrivateKey) {
			r := a.Receipt.Record
			r.State = rp.CIStateRunning
			r.StartedAt = r.AssignedAt
			a.Receipt, _ = rp.SignRemoteCIReceipt(r, "fixture", k)
		}, "worker", "reservation", strings.Repeat("a", 64), 2, nil, false},
		{"future assignment", func(a *TrustedDispatchAssignment, k ed25519.PrivateKey) {
			r := a.Receipt.Record
			r.AssignedAt = time.Now().Add(time.Hour)
			a.Receipt, _ = rp.SignRemoteCIReceipt(r, "fixture", k)
		}, "worker", "reservation", strings.Repeat("a", 64), 2, nil, false},
		{"missing lease", func(a *TrustedDispatchAssignment, _ ed25519.PrivateKey) { a.LeaseToken = "" }, "worker", "reservation", strings.Repeat("a", 64), 2, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, key := signedAssignmentFixture(t)
			if tc.mutate != nil {
				tc.mutate(&a, key)
			}
			p := &assignmentStoreProbe{}
			adapter := NewAssignmentRedemption(p, assignmentFixtureResolver{a, tc.resolveErr})
			e := adapter.RedeemBoundDispatch(context.Background(), tc.worker, tc.reservation, tc.generation, tc.digest)
			if (e == nil) != tc.ok {
				t.Fatalf("unexpected error %v", e)
			}
			if tc.ok {
				if p.calls != 1 || p.run != "app-run" || p.org != "org" || p.repo != "repo" || p.lease != "lease" {
					t.Fatal("controller assignment scope not used")
				}
			} else if p.calls != 0 {
				t.Fatal("denied assignment reached mutation")
			}
		})
	}
}
