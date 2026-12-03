package handlers

import (
	"strings"
	"testing"
)

func TestArtifactArchiveReceiptGate(t *testing.T) {
	s := artifactGCSnapshot{RunID: "run-1", ResourceID: "resource-1", RunStatus: "completed", LeaseState: "released", Kind: "workspace", AuthorityVerified: true, OwnershipVerified: true, QualificationVerified: true, EvidenceVerified: true, ReferencesChecked: true, Disposable: true}
	r := artifactArchiveReceipt{ArchiveSHA256: strings.Repeat("a", 64), ManifestSHA256: strings.Repeat("b", 64), Members: 8241, Verified: true}
	b := artifactArchiveBinding{RunID: "run-1", ResourceID: "resource-1", ArchiveSHA256: r.ArchiveSHA256, ManifestSHA256: r.ManifestSHA256, Members: r.Members, Trusted: true}
	for _, tc := range []struct {
		name   string
		change func(*artifactGCSnapshot, *artifactArchiveReceipt, *artifactArchiveBinding)
		want   bool
	}{
		{"verified", func(*artifactGCSnapshot, *artifactArchiveReceipt, *artifactArchiveBinding) {}, true},
		{"wrong run", func(_ *artifactGCSnapshot, _ *artifactArchiveReceipt, b *artifactArchiveBinding) { b.RunID = "other" }, false},
		{"wrong resource", func(_ *artifactGCSnapshot, _ *artifactArchiveReceipt, b *artifactArchiveBinding) {
			b.ResourceID = "other"
		}, false},
		{"untrusted binding", func(_ *artifactGCSnapshot, _ *artifactArchiveReceipt, b *artifactArchiveBinding) { b.Trusted = false }, false},
		{"unverified", func(_ *artifactGCSnapshot, r *artifactArchiveReceipt, _ *artifactArchiveBinding) { r.Verified = false }, false},
		{"archive mismatch", func(_ *artifactGCSnapshot, r *artifactArchiveReceipt, _ *artifactArchiveBinding) {
			r.ArchiveSHA256 = strings.Repeat("c", 64)
		}, false},
		{"manifest mismatch", func(_ *artifactGCSnapshot, r *artifactArchiveReceipt, _ *artifactArchiveBinding) {
			r.ManifestSHA256 = strings.Repeat("c", 64)
		}, false},
		{"member mismatch", func(_ *artifactGCSnapshot, r *artifactArchiveReceipt, _ *artifactArchiveBinding) { r.Members-- }, false},
		{"malformed digest", func(_ *artifactGCSnapshot, r *artifactArchiveReceipt, b *artifactArchiveBinding) {
			r.ArchiveSHA256 = "fake"
			b.ArchiveSHA256 = "fake"
		}, false},
		{"zero members", func(_ *artifactGCSnapshot, r *artifactArchiveReceipt, b *artifactArchiveBinding) {
			r.Members = 0
			b.Members = 0
		}, false},
		{"active lease", func(s *artifactGCSnapshot, _ *artifactArchiveReceipt, _ *artifactArchiveBinding) {
			s.LeaseState = "active"
		}, false},
		{"referenced", func(s *artifactGCSnapshot, _ *artifactArchiveReceipt, _ *artifactArchiveBinding) { s.Referenced = true }, false},
		{"wrong kind", func(s *artifactGCSnapshot, _ *artifactArchiveReceipt, _ *artifactArchiveBinding) { s.Kind = "database" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ss, rr, bb := s, r, b
			tc.change(&ss, &rr, &bb)
			if got := artifactArchiveVerifiedCandidate(ss, rr, bb); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}
