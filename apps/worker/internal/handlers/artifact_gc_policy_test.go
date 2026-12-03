package handlers

import "testing"

func TestArtifactGCEligibility(t *testing.T) {
	base := artifactGCSnapshot{
		RunID: "run-1", ResourceID: "volume-1", RunStatus: "completed",
		LeaseState: "released", AuthorityVerified: true, OwnershipVerified: true,
		QualificationVerified: true, EvidenceVerified: true, ReferencesChecked: true,
		Kind: "ci-volume", Disposable: true,
	}
	cases := []struct {
		name string
		edit func(*artifactGCSnapshot)
		want string
	}{
		{"qualified disposable volume", func(s *artifactGCSnapshot) {}, "candidate"},
		{"unknown authority", func(s *artifactGCSnapshot) { s.AuthorityVerified = false }, "preserve"},
		{"unverified ownership", func(s *artifactGCSnapshot) { s.OwnershipVerified = false }, "preserve"},
		{"running", func(s *artifactGCSnapshot) { s.RunStatus = "running" }, "preserve"},
		{"failed", func(s *artifactGCSnapshot) { s.RunStatus = "failed" }, "preserve"},
		{"active lease", func(s *artifactGCSnapshot) { s.LeaseState = "active" }, "preserve"},
		{"expired lease", func(s *artifactGCSnapshot) { s.LeaseState = "expired" }, "preserve"},
		{"missing lease state", func(s *artifactGCSnapshot) { s.LeaseState = "" }, "preserve"},
		{"recovery review required", func(s *artifactGCSnapshot) { s.RecoveryReviewRequired = true }, "preserve"},
		{"qualification not verified", func(s *artifactGCSnapshot) { s.QualificationVerified = false }, "preserve"},
		{"evidence not verified", func(s *artifactGCSnapshot) { s.EvidenceVerified = false }, "preserve"},
		{"unchecked references", func(s *artifactGCSnapshot) { s.ReferencesChecked = false }, "preserve"},
		{"referenced", func(s *artifactGCSnapshot) { s.Referenced = true }, "preserve"},
		{"unlabelled", func(s *artifactGCSnapshot) { s.Disposable = false }, "preserve"},
		{"database", func(s *artifactGCSnapshot) { s.Kind = "database" }, "preserve"},
		{"workspace", func(s *artifactGCSnapshot) { s.Kind = "workspace" }, "archive-candidate"},
		{"workspace not disposable", func(s *artifactGCSnapshot) { s.Kind = "workspace"; s.Disposable = false }, "preserve"},
		{"unknown type", func(s *artifactGCSnapshot) { s.Kind = "unknown" }, "preserve"},
		{"missing ID", func(s *artifactGCSnapshot) { s.ResourceID = "" }, "preserve"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := base
			tc.edit(&s)
			if got := artifactGCEligibility(s); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestArtifactStorageAdmission(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		free, reserved, floor, request int64
		verified                       bool
		want                           bool
	}{
		{"room", 100, 20, 35, 45, true, true},
		{"below floor", 100, 20, 35, 46, true, false},
		{"unknown reservation", 100, 0, 35, 1, false, false},
		{"negative reservation", 100, -1, 35, 1, true, false},
		{"negative request", 100, 0, 35, -1, true, false},
		{"zero floor", 100, 0, 0, 1, true, false},
		{"overcommitted", 10, 20, 1, 1, true, false},
		{"overflow resistant", 9223372036854775807, 9223372036854775806, 2, 1, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := artifactStorageAdmits(tc.free, tc.reserved, tc.floor, tc.request, tc.verified); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
