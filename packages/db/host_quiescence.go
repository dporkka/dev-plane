package db

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

// HostQuiescencePolicy is pinned controller configuration, never worker input.
// The host attestor must establish that the exact dispatched workload and its
// descendants have stopped and cannot be restarted before signing.
type HostQuiescencePolicy struct {
	WorkerID, KeyID string
	PublicKey       ed25519.PublicKey
}
type HostQuiescenceRecord struct {
	Version                                           int
	WorkerID, ReservationID                           string
	Generation                                        uint64
	CommandSHA256, TerminalSHA256, HostEvidenceSHA256 string
	ObservedAt                                        time.Time
}
type HostQuiescenceReceipt struct {
	Record           HostQuiescenceRecord
	KeyID, Signature string
}

func hostQuiescenceMessage(r HostQuiescenceReceipt) ([]byte, error) {
	b, e := json.Marshal(struct {
		Record HostQuiescenceRecord
		KeyID  string
	}{r.Record, r.KeyID})
	if e != nil {
		return nil, e
	}
	return append([]byte("dev-plane/host-quiescence/v1\x00"), b...), nil
}
func verifyHostQuiescence(worker, reservation string, g uint64, digest string, ciPolicy rp.RemoteCIPolicy, terminal rp.RemoteCIReceipt, p HostQuiescencePolicy, h HostQuiescenceReceipt, now time.Time) error {
	deny := errors.New("independent host quiescence evidence unavailable")
	if p.WorkerID != worker || p.KeyID == "" || p.KeyID == ciPolicy.SignerKeyID || len(p.PublicKey) != ed25519.PublicKeySize || p.PublicKey.Equal(ciPolicy.PublicKey) || h.KeyID != p.KeyID {
		return deny
	}
	r := h.Record
	raw, e := json.Marshal(terminal)
	if e != nil {
		return e
	}
	if r.Version != 1 || r.WorkerID != worker || r.ReservationID != reservation || r.Generation != g || r.CommandSHA256 != digest || r.TerminalSHA256 != assignmentHash(raw) || !commandDigestValid(r.HostEvidenceSHA256) || r.ObservedAt.IsZero() || r.ObservedAt.Before(terminal.Record.FinishedAt) || r.ObservedAt.After(now) || r.ObservedAt.Before(now.Add(-5*time.Minute)) {
		return deny
	}
	sig, e := base64.StdEncoding.Strict().DecodeString(h.Signature)
	if e != nil || len(sig) != ed25519.SignatureSize {
		return deny
	}
	msg, e := hostQuiescenceMessage(h)
	if e != nil {
		return e
	}
	if !ed25519.Verify(p.PublicKey, msg, sig) {
		return deny
	}
	return nil
}
