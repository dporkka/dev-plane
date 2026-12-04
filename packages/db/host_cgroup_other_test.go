//go:build !linux

package db

import (
	"crypto/ed25519"
	rp "github.com/ai-dev-control-plane/repoprotocol"
	"testing"
)

func kernelHostReceiptFixture(t *testing.T, x TrustedDispatchAssignment, ciKey ed25519.PrivateKey) (rp.RemoteCIReceipt, HostQuiescencePolicy, HostQuiescenceReceipt, bool) {
	return rp.RemoteCIReceipt{}, HostQuiescencePolicy{}, HostQuiescenceReceipt{}, false
}
