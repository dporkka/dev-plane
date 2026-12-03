package handlers

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/runtimes"
)

type boundPlacementKey struct{}
type boundPlacementContext struct {
	owner *CanonicalRunPlacement
	fence reservationFence
}

// BoundRedemptionGate is trusted worker wiring for the opt-in runtime entrypoint.
// It never interprets a placement provider generation as a DB worker generation.
// The controller-issued command scope and digest must already bind both authorities.
type BoundRedemptionGate struct {
	placement *CanonicalRunPlacement
	endpoint  string
	client    *http.Client
	transport *http.Transport
}

func NewBoundRedemptionGate(p *CanonicalRunPlacement, endpoint string, roots *x509.CertPool, cert tls.Certificate) (*BoundRedemptionGate, error) {
	u, e := url.Parse(endpoint)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "/v1/worker-dispatch/redeem" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || p == nil || p.db == nil || p.requester == nil || !p.config.valid() || roots == nil || len(cert.Certificate) == 0 || cert.PrivateKey == nil {
		return nil, errors.New("invalid bound redemption configuration")
	}
	leaf, e := x509.ParseCertificate(cert.Certificate[0])
	if e != nil || len(leaf.URIs) != 1 || leaf.URIs[0].String() != "spiffe://dev-plane/workers/"+p.config.NodeID {
		return nil, errors.New("wrong bound worker certificate identity")
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots.Clone(), Certificates: []tls.Certificate{cert}}, DisableKeepAlives: true}
	c := &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &BoundRedemptionGate{p, u.String(), c, tr}, nil
}
func (g *BoundRedemptionGate) Close() {
	if g != nil && g.transport != nil {
		g.transport.CloseIdleConnections()
	}
}

func (g *BoundRedemptionGate) Check(ctx context.Context, s runtimes.BoundCommandScope) error {
	if g == nil || g.placement == nil || ctx.Err() != nil {
		return errors.New("bound lease unavailable")
	}
	p := g.placement
	token, _ := ctx.Value(runLeaseTokenKey{}).(string)
	active, ok := ctx.Value(boundPlacementKey{}).(boundPlacementContext)
	f := active.fence
	if !ok || active.owner != p || token == "" || s.WorkerID != p.config.NodeID || s.WorkerID != f.ProviderID || s.PlacementID != f.ReservationID || s.PlacementEpoch != f.Epoch || s.HolderSHA256 != f.HolderID || f.HolderID != placementHolder(s.RunID, token) || f.ConsumerID != "dev-plane.run."+s.RunID || s.Generation == 0 || s.ReservationID == "" || s.RepositoryID == "" || s.SessionID == "" {
		return errors.New("bound placement scope mismatch")
	}
	var owned int
	if e := p.db.QueryRowContext(ctx, `SELECT 1 FROM agent_runs ar JOIN tasks t ON t.id=ar.task_id WHERE ar.id=$1 AND ar.execution_lease_token=$2 AND ar.execution_lease_expires_at>$3 AND ar.recovery_review_required_at IS NULL AND ar.status IN ('queued','admitting','running') AND t.repository_id=$4 AND t.deleted_at IS NULL`, s.RunID, token, time.Now().UTC(), s.RepositoryID).Scan(&owned); e != nil {
		return errors.New("bound run lease or repository unavailable")
	}
	return p.validate(ctx, f)
}

func (g *BoundRedemptionGate) Redeem(ctx context.Context, s runtimes.BoundCommandScope, digest string) error {
	b, e := hex.DecodeString(digest)
	if e != nil || len(b) != 32 || digest != strings.ToLower(digest) {
		return errors.New("invalid bound digest")
	}
	if e = g.Check(ctx, s); e != nil {
		return e
	}
	payload, e := json.Marshal(struct {
		Reservation string `json:"reservation_id"`
		Generation  uint64 `json:"generation"`
		Digest      string `json:"command_sha256"`
	}{s.ReservationID, s.Generation, digest})
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint, bytes.NewReader(payload))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	// No idempotency key, redirect or retry loop. Ambiguous outcome remains outstanding.
	resp, e := g.client.Do(req)
	if e != nil {
		return errors.New("bound redemption outcome uncertain")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return errors.New("bound redemption denied or uncertain")
	}
	return nil
}
