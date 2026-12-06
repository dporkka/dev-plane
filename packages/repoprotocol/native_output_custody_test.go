package repoprotocol

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func outputCustodyFixture(t *testing.T, outcome CIOutcome, exit int, raw []byte) (RemoteCIReceipt, RemoteCIPolicy) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	h := sha256.Sum256(raw)
	rec := RemoteCIRecord{Version: 1, Provider: "woodpecker", Repository: "fixture/repo", HeadSHA: strings.Repeat("a", 40),
		PipelineID: "pipeline", DefinitionSHA256: strings.Repeat("b", 64), RunID: "run", JobID: "job", AttemptID: "attempt", WorkerID: "worker", State: CIStateTerminal, Outcome: outcome, ExitCode: &exit, QueuedAt: now, AssignedAt: now.Add(time.Second), StartedAt: now.Add(2 * time.Second), FinishedAt: now.Add(3 * time.Second),
		Artifacts: []CIArtifact{{Name: "native-output.json", SHA256: hex.EncodeToString(h[:]), SizeBytes: int64(len(raw))}}}
	r, err := SignRemoteCIReceipt(rec, "fixture-key", priv)
	if err != nil {
		t.Fatal(err)
	}
	p := RemoteCIPolicy{Provider: rec.Provider, Repository: rec.Repository, DefinitionSHA256: rec.DefinitionSHA256, SignerKeyID: "fixture-key", PublicKey: pub, PipelineID: rec.PipelineID, RunID: rec.RunID, JobID: rec.JobID, AttemptID: rec.AttemptID}
	return r, p
}

func TestNativeOutputCustodyExactAttempt(t *testing.T) {
	raw := []byte(`{"stdout":"b3V0","stderr":"ZXJy","exit_code":1}`)
	r, p := outputCustodyFixture(t, CIOutcomeTestsFailed, 1, raw)
	got, err := VerifyNativeOutputCapture(raw, r, r.Record.HeadSHA, p)
	if err != nil || got.ExitCode != 1 || string(got.Stdout) != "out" || string(got.Stderr) != "err" {
		t.Fatalf("%+v %v", got, err)
	}
	if r.Verify(r.Record.HeadSHA, p) == nil {
		t.Fatal("failed observation became release eligible")
	}
	for _, tc := range []struct {
		name   string
		change func(*RemoteCIPolicy)
	}{
		{"missing attempt", func(p *RemoteCIPolicy) { p.AttemptID = "" }},
		{"stale attempt", func(p *RemoteCIPolicy) { p.AttemptID = "other" }},
		{"foreign repo", func(p *RemoteCIPolicy) { p.Repository = "other/repo" }},
		{"other pipeline", func(p *RemoteCIPolicy) { p.PipelineID = "other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := p
			tc.change(&q)
			if _, err := VerifyNativeOutputCapture(raw, r, r.Record.HeadSHA, q); err == nil {
				t.Fatal("mismatch accepted")
			}
		})
	}
	if _, err := VerifyNativeOutputCapture(raw, r, strings.Repeat("c", 40), p); err == nil {
		t.Fatal("wrong head accepted")
	}
	tampered := append([]byte(nil), raw...)
	tampered[12] = 'A'
	if _, err := VerifyNativeOutputCapture(tampered, r, r.Record.HeadSHA, p); err == nil {
		t.Fatal("tampered raw accepted")
	}
}

func TestNativeOutputCustodyRejectsNonNativeOrInconsistent(t *testing.T) {
	for _, raw := range [][]byte{
		[]byte(`{"stdout":"b3V0","stderr":null,"exit_code":0}`),
		[]byte(`{"stdout":"b3V0","stderr":null,"exit_code":1,"compacted":true}`),
		[]byte(`{"stdout":"b3V0","stderr":null,"exit_code":1,"exit_code":1}`),
		[]byte(`{"stderr":null,"stdout":"b3V0","exit_code":1}`),
		[]byte(`{"stdout":"b3V0","exit_code":1}`),
	} {
		r, p := outputCustodyFixture(t, CIOutcomeTestsFailed, 1, raw)
		if _, err := VerifyNativeOutputCapture(raw, r, r.Record.HeadSHA, p); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
func TestNativeOutputCustodySuccessAndBounds(t *testing.T) {
	raw := []byte(`{"stdout":"b3V0","stderr":null,"exit_code":0}`)
	r, p := outputCustodyFixture(t, CIOutcomePassed, 0, raw)
	if _, err := VerifyNativeOutputCapture(raw, r, r.Record.HeadSHA, p); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyNativeOutputCapture(make([]byte, 12<<20+1), r, r.Record.HeadSHA, p); err == nil {
		t.Fatal("oversized encoded")
	}
	large, _ := json.Marshal(struct {
		Stdout   []byte `json:"stdout"`
		Stderr   []byte `json:"stderr"`
		ExitCode int    `json:"exit_code"`
	}{Stdout: make([]byte, 8<<20+1)})
	r, p = outputCustodyFixture(t, CIOutcomePassed, 0, large)
	if _, err := VerifyNativeOutputCapture(large, r, r.Record.HeadSHA, p); err == nil {
		t.Fatal("oversized decoded")
	}
}
