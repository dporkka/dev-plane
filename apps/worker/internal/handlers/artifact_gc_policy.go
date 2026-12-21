package handlers

// artifactGCSnapshot is a read-only projection of authoritative run, resource,
// reference and evidence state. Unknown facts must not be represented as verified.
// A candidate is not permission to delete. A future executor must obtain an
// atomic allocator/maintenance claim, revalidate identity and evidence under
// that claim, and record an idempotent durable outcome before releasing it.
type artifactGCSnapshot struct {
	RunID, ResourceID, RunStatus, LeaseState, Kind              string
	AuthorityVerified, OwnershipVerified, QualificationVerified bool
	EvidenceVerified, ReferencesChecked, Referenced, Disposable bool
	RecoveryReviewRequired                                      bool
}

func artifactGCEligibility(s artifactGCSnapshot) string {
	if s.RunID == "" || s.ResourceID == "" || s.RunStatus != "completed" ||
		s.LeaseState != "released" || s.RecoveryReviewRequired ||
		!s.AuthorityVerified || !s.OwnershipVerified || !s.QualificationVerified ||
		!s.EvidenceVerified || !s.ReferencesChecked || s.Referenced || !s.Disposable {
		return "preserve"
	}
	switch s.Kind {
	case "ci-volume", "reproducible-cache":
		return "candidate"
	case "workspace":
		return "archive-candidate"
	default:
		return "preserve"
	}
}

// artifactStorageAdmits checks a single volume's physical headroom with a
// verified reservation snapshot. Use subtraction to avoid signed overflow.
// Callers must make the reservation atomically; this function does not claim it.
func artifactStorageAdmits(free, reserved, floor, request int64, verified bool) bool {
	if !verified || free < 0 || reserved < 0 || floor <= 0 || request < 0 || reserved > free {
		return false
	}
	remaining := free - reserved
	return remaining >= floor && request <= remaining-floor
}
