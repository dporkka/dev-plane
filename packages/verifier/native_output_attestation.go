package verifier

import (
	"context"
	"errors"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

// AuthoritativeNativeOutputReader is a trusted host custody adapter, not a
// job-provided log reader. It must independently resolve the exact admitted
// attempt and obtain complete native output with bounded I/O. No live adapter
// is wired by this boundary.
type AuthoritativeNativeOutputReader interface {
	ReadNativeOutput(context.Context, RemoteCIQuery) ([]byte, error)
}

// AttestNativeOutput uses the existing exact-attempt attestor, requiring
// independent custody of the original output. No receipt is returned unless
// the native capture matches its signed artifact and native exit status.
// This does not grant repair or landing authority.
func (a RemoteCIAttestor) AttestNativeOutput(ctx context.Context, q RemoteCIQuery, host AuthoritativeNativeOutputReader) (rp.RemoteCIReceipt, error) {
	var empty rp.RemoteCIReceipt
	if a.Policy.Purpose != "" || host == nil {
		return empty, errors.New("generic CI policy and trusted native output custody required")
	}
	record, err := a.fetchAuthoritativeRecord(ctx, q)
	if err != nil {
		return empty, err
	}
	if record.State != rp.CIStateTerminal || (record.Outcome != rp.CIOutcomePassed && record.Outcome != rp.CIOutcomeTestsFailed) || record.ExitCode == nil {
		return empty, errors.New("native output requires a completed execution")
	}
	matches := 0
	for _, artifact := range record.Artifacts {
		if artifact.Name == rp.SecurityScanManifestName {
			return empty, errors.New("security scan artifact requires guarded attestor")
		}
		if artifact.Name == rp.NativeOutputArtifact {
			if artifact.SizeBytes <= 0 || artifact.SizeBytes > 12<<20 {
				return empty, errors.New("native output artifact outside bounds")
			}
			matches++
		}
	}
	if matches != 1 {
		return empty, errors.New("one native output artifact required")
	}
	raw, err := host.ReadNativeOutput(ctx, q)
	if err != nil {
		return empty, err
	}
	if err = ctx.Err(); err != nil {
		return empty, err
	}
	// Signature stays local until the signed-artifact verifier checks custody.
	// No unqualified signature is returned or published.
	receipt, err := rp.SignRemoteCIReceipt(record, a.Policy.SignerKeyID, a.PrivateKey)
	if err != nil {
		return empty, err
	}
	if _, err = rp.VerifyNativeOutputCapture(raw, receipt, q.HeadSHA, a.Policy); err != nil {
		return empty, err
	}
	if err = ctx.Err(); err != nil {
		return empty, err
	}
	return receipt, nil
}
