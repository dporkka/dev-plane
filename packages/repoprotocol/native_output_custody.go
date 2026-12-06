package repoprotocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// NativeOutputArtifact is the exact, unprojected outputview.Result JSON.
// A trusted attestor must independently obtain it from the native execution.
const NativeOutputArtifact = "native-output.json"
const maxNativeOutputBytes = 8 << 20
const maxNativeOutputEncoded = 12 << 20

type NativeOutputCapture struct {
	Stdout   []byte `json:"stdout"`
	Stderr   []byte `json:"stderr"`
	ExitCode int    `json:"exit_code"`
}

// VerifyNativeOutputCapture binds canonical raw output to the signed current
// CI attempt. This is observation custody, not release eligibility, repair
// authorization or proof that a worker independently captured the bytes.
// The caller must provide trusted policy, exact head and custody bytes.
func VerifyNativeOutputCapture(raw []byte, receipt RemoteCIReceipt, head string, policy RemoteCIPolicy) (NativeOutputCapture, error) {
	var zero NativeOutputCapture
	if len(raw) == 0 || len(raw) > maxNativeOutputEncoded || policy.Purpose != "" || receipt.Purpose != "" {
		return zero, errors.New("invalid native output custody input")
	}
	if err := receipt.VerifyObservation(policy); err != nil {
		return zero, err
	}
	r := receipt.Record
	if (!validHexDigest(head, 40) && !validHexDigest(head, 64)) || r.HeadSHA != head ||
		r.State != CIStateTerminal || (r.Outcome != CIOutcomePassed && r.Outcome != CIOutcomeTestsFailed) || r.ExitCode == nil {
		return zero, errors.New("native output requires exact terminal execution")
	}
	for _, id := range []string{policy.PipelineID, policy.RunID, policy.JobID, policy.AttemptID} {
		if !validateCIName(id) {
			return zero, errors.New("native output requires exact attempt pins")
		}
	}
	if r.PipelineID != policy.PipelineID || r.RunID != policy.RunID || r.JobID != policy.JobID || r.AttemptID != policy.AttemptID {
		return zero, errors.New("native output attempt mismatch")
	}
	h := sha256.Sum256(raw)
	matches := 0
	for _, a := range r.Artifacts {
		if a.Name == NativeOutputArtifact && a.SizeBytes == int64(len(raw)) && a.SHA256 == hex.EncodeToString(h[:]) {
			matches++
		}
	}
	if matches != 1 {
		return zero, errors.New("signed native output artifact required")
	}
	var result NativeOutputCapture
	if err := json.Unmarshal(raw, &result); err != nil {
		return zero, err
	}
	if len(result.Stdout) > maxNativeOutputBytes || len(result.Stderr) > maxNativeOutputBytes-len(result.Stdout) || result.ExitCode != *r.ExitCode {
		return zero, errors.New("native output bounds or exit mismatch")
	}
	canonical, err := json.Marshal(result)
	if err != nil || !bytes.Equal(canonical, raw) {
		return zero, errors.New("noncanonical native output")
	}
	return result, nil
}
