package handlers

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/ai-dev-control-plane/execution/buildrecipe"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

const checkpointVerifierPath = "/internal/checkpoint/v1/verify"
const checkpointVerifierMaxRequest = 96 << 10

type checkpointVerifierRequest struct {
	RunID      string                        `json:"run_id"`
	LeaseToken string                        `json:"lease_token"`
	Receipt    buildrecipe.CheckpointReceipt `json:"receipt"`
	Signature  []byte                        `json:"signature"`
}

type checkpointVerifierCommit func(context.Context, checkpointVerifierRequest) (bool, error)

// NewCheckpointVerifierHandler is an opt-in internal handler, not a deployed
// endpoint. The dedicated server must enforce verified client certificates,
// TLS 1.3, bounded connections/read deadlines and separately scoped DB login.
// Each certificate fingerprint maps to exactly one admitted run; this is
// transport restriction only, never an execution grant or issuer policy.
func NewCheckpointVerifierHandler(db *sql.DB, clients map[[32]byte]string) (http.Handler, error) {
	if db == nil {
		return nil, ErrRunLeaseUnavailable
	}
	if _, ok := db.Driver().(*pq.Driver); !ok || len(clients) == 0 {
		return nil, ErrRunLeaseUnavailable
	}
	for _, run := range clients {
		id, err := uuid.Parse(run)
		if err != nil || id.String() != run || id == uuid.Nil {
			return nil, ErrRunLeaseUnavailable
		}
	}
	m := NewRunLeaseManager(db, nil)
	return newCheckpointVerifierHandler(clients, func(ctx context.Context, r checkpointVerifierRequest) (bool, error) {
		return m.recordWorkerCheckpointWithLock(ctx, r.RunID, r.LeaseToken, r.Receipt, r.Signature, resolvePostgresWorkerCheckpoint, lockVerifierCheckpointRun)
	}), nil
}

func newCheckpointVerifierHandler(clients map[[32]byte]string, commit checkpointVerifierCommit) http.Handler {
	pins := make(map[[32]byte]string, len(clients))
	for k, v := range clients {
		pins[k] = v
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		deny := func(code int) { http.Error(w, http.StatusText(code), code) }
		if r.URL.Path != checkpointVerifierPath || r.URL.RawQuery != "" {
			deny(http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			deny(http.StatusMethodNotAllowed)
			return
		}
		state := r.TLS
		if state == nil || !state.HandshakeComplete || state.Version < tls.VersionTLS13 || len(state.PeerCertificates) == 0 || len(state.VerifiedChains) == 0 {
			deny(http.StatusUnauthorized)
			return
		}
		leaf := state.PeerCertificates[0]
		verified := false
		for _, chain := range state.VerifiedChains {
			if len(chain) > 0 && bytes.Equal(chain[0].Raw, leaf.Raw) {
				verified = true
				break
			}
		}
		run, known := pins[sha256.Sum256(leaf.Raw)]
		if !verified || !known || commit == nil {
			deny(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Content-Type") != "application/json" {
			deny(http.StatusBadRequest)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, checkpointVerifierMaxRequest))
		if err != nil {
			deny(http.StatusBadRequest)
			return
		}
		var req checkpointVerifierRequest
		if err = json.Unmarshal(raw, &req); err != nil {
			deny(http.StatusBadRequest)
			return
		}
		canonical, err := json.Marshal(req)
		if err != nil || !bytes.Equal(raw, canonical) || req.LeaseToken == "" || len(req.LeaseToken) > 256 || len(req.Signature) != ed25519.SignatureSize {
			deny(http.StatusBadRequest)
			return
		}
		if req.RunID != run || req.Receipt.Intent.RunID != run {
			deny(http.StatusForbidden)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		replay, err := commit(ctx, req)
		if err != nil {
			deny(http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Replay bool `json:"replay"`
		}{replay})
	})
}

// The explicit SQL provisioning script supplies a narrow row-lock function.
// No broad agent_runs SELECT/UPDATE privilege is required by the verifier.
func lockVerifierCheckpointRun(ctx context.Context, tx *sql.Tx, run, token string) (sql.NullTime, error) {
	var expiry sql.NullTime
	err := tx.QueryRowContext(ctx, "SELECT public.devplane_checkpoint_lock_run($1::uuid,$2)", run, token).Scan(&expiry)
	return expiry, err
}
