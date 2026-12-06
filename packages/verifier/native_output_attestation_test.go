package verifier

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

type nativeFixtureReader struct {
	raw   []byte
	err   error
	calls int
	query RemoteCIQuery
}

func (r *nativeFixtureReader) ReadNativeOutput(_ context.Context, q RemoteCIQuery) ([]byte, error) {
	r.calls++
	r.query = q
	return r.raw, r.err
}
func nativeAttestationFixture(t *testing.T) (RemoteCIAttestor, RemoteCIQuery, *ciSourceStub, *nativeFixtureReader) {
	t.Helper()
	a, q, s := remoteCISetup(t)
	raw := []byte(`{"stdout":"b3V0","stderr":"ZXJy","exit_code":1}`)
	sum := sha256.Sum256(raw)
	s.record.Outcome = rp.CIOutcomeTestsFailed
	s.record.ExitCode = ciCode(1)
	s.record.Artifacts = []rp.CIArtifact{{Name: rp.NativeOutputArtifact, SHA256: hex.EncodeToString(sum[:]), SizeBytes: int64(len(raw))}}
	return a, q, s, &nativeFixtureReader{raw: raw}
}

func TestGenericAttestorRejectsNativeOutputArtifact(t *testing.T) {
	a, q, _, _ := nativeAttestationFixture(t)
	if receipt, err := a.Attest(context.Background(), q); err == nil || receipt.Signature != "" {
		t.Fatal("generic signer accepted unverified native output")
	}
}
func TestNativeOutputAttestorBindsExactCustody(t *testing.T) {
	a, q, _, reader := nativeAttestationFixture(t)
	r, err := a.AttestNativeOutput(context.Background(), q, reader)
	if err != nil || reader.calls != 1 || reader.query != q {
		t.Fatalf("attest: %v", err)
	}
	got, err := rp.VerifyNativeOutputCapture(reader.raw, r, q.HeadSHA, a.Policy)
	if err != nil || got.ExitCode != 1 || string(got.Stderr) != "err" {
		t.Fatalf("native verification: %+v %v", got, err)
	}
	if r.Verify(q.HeadSHA, a.Policy) == nil {
		t.Fatal("failed job passed release")
	}
}
func TestNativeOutputAttestorRejectsUntrustedCustody(t *testing.T) {
	for _, name := range []string{"missing reader", "unavailable", "tampered", "stale attempt", "foreign policy", "missing artifact", "security artifact", "bad exit"} {
		t.Run(name, func(t *testing.T) {
			a, q, s, reader := nativeAttestationFixture(t)
			var host AuthoritativeNativeOutputReader = reader
			switch name {
			case "missing reader":
				host = nil
			case "unavailable":
				reader.err = errors.New("offline")
			case "tampered":
				reader.raw = []byte(`{"stdout":"eA==","stderr":null,"exit_code":1}`)
			case "stale attempt":
				q.AttemptID = "stale"
			case "foreign policy":
				a.Policy.Repository = "other/repo"
			case "missing artifact":
				s.record.Artifacts = nil
			case "security artifact":
				s.record.Artifacts = append(s.record.Artifacts, rp.CIArtifact{Name: rp.SecurityScanManifestName, SHA256: strings.Repeat("a", 64), SizeBytes: 1})
			case "bad exit":
				s.record.Outcome = rp.CIOutcomePassed
				s.record.ExitCode = ciCode(0)
			}
			r, err := a.AttestNativeOutput(context.Background(), q, host)
			if err == nil || r.Signature != "" {
				t.Fatal("untrusted custody signed")
			}
			if (name == "stale attempt" || name == "foreign policy" || name == "missing artifact" || name == "security artifact") && reader.calls != 0 {
				t.Fatal("opened custody before scope/artifact admission")
			}
		})
	}
}
