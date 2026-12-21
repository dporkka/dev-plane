package handlers

import (
	"encoding/hex"
	"strings"
)

// Receipt matches the read-only scripts/artifact-archive/verify.py output.
// The verifier alone cannot grant authority to remove a source.
type artifactArchiveReceipt struct {
	ArchiveSHA256  string `json:"archive_sha256"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Members        int64  `json:"members"`
	Verified       bool   `json:"verified"`
}

// Binding must be loaded from a trusted durable resource/evidence registry,
// not inferred from the receipt or supplied by the workload.
type artifactArchiveBinding struct {
	RunID, ResourceID, ArchiveSHA256, ManifestSHA256 string
	Members                                          int64
	Trusted                                          bool
}

func validArchiveDigest(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && s == strings.ToLower(s)
}

// artifactArchiveVerifiedCandidate is an advisory evidence gate only.
// Revalidate under the allocator claim; never use this as delete permission.
func artifactArchiveVerifiedCandidate(s artifactGCSnapshot, r artifactArchiveReceipt, b artifactArchiveBinding) bool {
	return artifactGCEligibility(s) == "archive-candidate" && b.Trusted && b.RunID == s.RunID && b.ResourceID == s.ResourceID && r.Verified && r.Members > 0 && r.Members == b.Members && validArchiveDigest(r.ArchiveSHA256) && validArchiveDigest(r.ManifestSHA256) && r.ArchiveSHA256 == b.ArchiveSHA256 && r.ManifestSHA256 == b.ManifestSHA256
}
