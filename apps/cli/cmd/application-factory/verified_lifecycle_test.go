package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestVerifiedLifecycleRejectsForgedAndUnsupported(t *testing.T) {
	r, dir, head := referenceFixture(t)
	for _, target := range []string{valid, strings.Replace(scaffoldManifest, "inventory-demo", "other", 1)} {
		if _, err := verifiedLifecycle(context.Background(), strings.NewReader(scaffoldManifest), strings.NewReader(target), bytes.NewReader(receiptJSON(t, r)), dir, "local/inventory-demo", head); err == nil {
			t.Fatalf("accepted %s", target)
		}
	}
	r.TreeSHA256 = strings.Repeat("0", 64)
	if _, err := verifiedLifecycle(context.Background(), strings.NewReader(scaffoldManifest), strings.NewReader(scaffoldManifest), bytes.NewReader(receiptJSON(t, r)), dir, "local/inventory-demo", head); err == nil {
		t.Fatal("forged baseline accepted")
	}
}

func TestVerifiedLifecycleNoopAndLaterHead(t *testing.T) {
	r, dir, head := referenceFixture(t)
	call := func(h string) (VerifiedLifecycleReport, error) {
		return verifiedLifecycle(context.Background(), strings.NewReader(scaffoldManifest), strings.NewReader(scaffoldManifest), bytes.NewReader(receiptJSON(t, r)), dir, "local/inventory-demo", h)
	}
	v, err := call(head)
	if err != nil || len(v.ProviderChanges) != 0 || len(v.Plan.Requalify) != 0 || v.DesiredTreeSHA256 != r.TreeSHA256 {
		t.Fatalf("noop: %+v %v", v, err)
	}
	gitTest(t, dir, "commit", "--allow-empty", "-qm", "later")
	if _, err := call(gitTest(t, dir, "rev-parse", "HEAD")); err == nil {
		t.Fatal("later head accepted")
	}
}
