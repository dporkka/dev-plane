//go:build linux

package main

import (
	"errors"
	"testing"
)

func TestReferenceCancellationEvidenceRejectsSpuriousFailure(t *testing.T) {
	cases := []referenceCancellationResult{
		{receipt: privateReferenceReceipt{Status: "metadata-verified"}, verifyErr: errors.New("unexpected receipt")},
		{verifyErr: errors.New("private reference principal lookup failed"), transportErr: errors.New("executable unavailable")},
		{},
	}
	for i, r := range cases {
		if validateReferenceCancellation(r) == nil {
			t.Fatalf("spurious cancellation evidence accepted: %d", i)
		}
	}
}
