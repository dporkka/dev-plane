package db

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// WorkerDispatchRedeemer is implemented by DB. Mount this handler only on
// a dedicated mutual-TLS controller listener with enrolled worker CAs.
// No worker credential is accepted through forwarding headers or JSON.
type WorkerDispatchRedeemer interface {
	RedeemBoundDispatch(context.Context, string, string, uint64, string) error
}

func NewWorkerRedemptionHandler(store WorkerDispatchRedeemer, roots *x509.CertPool) http.Handler {
	if roots != nil {
		roots = roots.Clone()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/worker-dispatch/redeem" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		id := authenticatedWorker(r, roots)
		if id == "" || store == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Reservation string `json:"reservation_id"`
			Generation  uint64 `json:"generation"`
			Digest      string `json:"command_sha256"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil || strings.TrimSpace(req.Reservation) == "" || len(req.Reservation) > 256 || req.Generation == 0 || !commandDigestValid(req.Digest) {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		var trailing any
		if decoder.Decode(&trailing) != io.EOF {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if err := store.RedeemBoundDispatch(r.Context(), id, req.Reservation, req.Generation, req.Digest); err != nil {
			http.Error(w, "dispatch denied", http.StatusConflict)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	})
}

func authenticatedWorker(r *http.Request, roots *x509.CertPool) string {
	if roots == nil || r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 {
		return ""
	}
	leaf := r.TLS.PeerCertificates[0]
	intermediates := x509.NewCertPool()
	for _, cert := range r.TLS.PeerCertificates[1:] {
		intermediates.AddCert(cert)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		return ""
	}
	if len(leaf.URIs) != 1 {
		return ""
	}
	u := leaf.URIs[0]
	if u.Scheme != "spiffe" || u.Host != "dev-plane" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || u.Opaque != "" || !strings.HasPrefix(u.Path, "/workers/") {
		return ""
	}
	id := strings.TrimPrefix(u.Path, "/workers/")
	if id == "" || len(id) > 128 {
		return ""
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return ""
		}
	}
	return id
}
