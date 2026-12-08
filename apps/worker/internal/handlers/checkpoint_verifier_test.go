package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ai-dev-control-plane/execution"
)

func TestCheckpointVerifierTransport(t *testing.T) {
	const run = "a0000000-0000-4000-8000-000000000006"
	const foreign = "b0000000-0000-4000-8000-000000000006"
	leaf := &x509.Certificate{Raw: []byte("synthetic verified leaf")}
	pin := sha256.Sum256(leaf.Raw)
	calls := 0
	h := newCheckpointVerifierHandler(map[[32]byte]string{pin: run}, func(ctx context.Context, r checkpointVerifierRequest) (bool, error) {
		calls++
		if r.RunID != run || r.LeaseToken != "fixture-owner" || ctx.Err() != nil {
			t.Fatal("invalid request dispatched")
		}
		return false, nil
	})
	req := checkpointVerifierRequest{RunID: run, LeaseToken: "fixture-owner", Signature: make([]byte, 64)}
	req.Receipt.Intent = execution.EffectIntent{RunID: run}
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	verified := &tls.ConnectionState{HandshakeComplete: true, Version: tls.VersionTLS13, PeerCertificates: []*x509.Certificate{leaf}, VerifiedChains: [][]*x509.Certificate{{leaf}}}
	send := func(method, path string, body []byte, state *tls.ConnectionState) int {
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.TLS = state
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if got := send("POST", "/internal/checkpoint/v1/verify", raw, nil); got != 401 {
		t.Fatal(got)
	}
	unverified := &tls.ConnectionState{HandshakeComplete: true, Version: tls.VersionTLS13, PeerCertificates: []*x509.Certificate{leaf}}
	if got := send("POST", "/internal/checkpoint/v1/verify", raw, unverified); got != 401 {
		t.Fatal(got)
	}
	if got := send("GET", "/internal/checkpoint/v1/verify", raw, verified); got != 405 {
		t.Fatal(got)
	}
	if got := send("POST", "/wrong", raw, verified); got != 404 {
		t.Fatal(got)
	}
	if got := send("POST", "/internal/checkpoint/v1/verify", []byte(strings.Repeat("x", 100<<10)), verified); got != 400 {
		t.Fatal(got)
	}
	if got := send("POST", "/internal/checkpoint/v1/verify", append(append([]byte{}, raw...), []byte("{}")...), verified); got != 400 {
		t.Fatal(got)
	}
	req.RunID = foreign
	req.Receipt.Intent.RunID = foreign
	other, _ := json.Marshal(req)
	if got := send("POST", "/internal/checkpoint/v1/verify", other, verified); got != 403 {
		t.Fatal(got)
	}
	if calls != 0 {
		t.Fatal("denied request dispatched")
	}
	if got := send("POST", "/internal/checkpoint/v1/verify", raw, verified); got != 200 || calls != 1 {
		t.Fatal(got, calls)
	}
}
