//go:build linux

package main

import (
	"errors"
	"os/exec"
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

func TestReferenceCancellationEvidenceRejectsOrdinaryChildExit(t *testing.T) {
	setupReferenceChild(t, "exit", "")
	api := &referenceCancellationAPI{}
	receipt, err := verifyPrivateReference(t.Context(), []byte(privateMetadataFixture), digest([]byte(privateMetadataFixture)), api)
	var exit *exec.ExitError
	if !errors.As(api.err, &exit) || exit.ExitCode() != 48 {
		t.Fatalf("ordinary child did not exit as intended: %v", api.err)
	}
	if validateReferenceCancellation(referenceCancellationResult{receipt, err, api.err}) == nil {
		t.Fatal("ordinary exit was accepted as cancellation evidence")
	}
}
