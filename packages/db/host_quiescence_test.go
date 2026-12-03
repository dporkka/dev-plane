package db

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	rp "github.com/ai-dev-control-plane/repoprotocol"
	"strings"
	"testing"
	"time"
)

func hostFixture(t *testing.T, x TrustedDispatchAssignment, terminal rp.RemoteCIReceipt) (HostQuiescencePolicy, HostQuiescenceReceipt, ed25519.PrivateKey) {
	t.Helper()
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(terminal)
	if e != nil {
		t.Fatal(e)
	}
	p := HostQuiescencePolicy{WorkerID: x.WorkerID, KeyID: "host-fixture", PublicKey: pub}
	r := HostQuiescenceReceipt{KeyID: p.KeyID, Record: HostQuiescenceRecord{Version: 1, WorkerID: x.WorkerID, ReservationID: x.ReservationID, Generation: x.Generation, CommandSHA256: x.CommandSHA256, TerminalSHA256: assignmentHash(raw), HostEvidenceSHA256: strings.Repeat("e", 64), ObservedAt: time.Now().UTC()}}
	return p, signHostFixture(t, r, key), key
}
func signHostFixture(t *testing.T, r HostQuiescenceReceipt, key ed25519.PrivateKey) HostQuiescenceReceipt {
	t.Helper()
	msg, e := hostQuiescenceMessage(r)
	if e != nil {
		t.Fatal(e)
	}
	r.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, msg))
	return r
}
