package verification

import (
	"encoding/json"
	"testing"
	"time"
)

func TestRejectContradictoryCheckResultAtEveryEvidenceBoundary(t *testing.T) {
	c := Contract{Version: ContractVersion, Checks: []Check{
		{ID: "required", Command: "cargo test", Required: true},
		{ID: "optional", Command: "cargo check"},
	}}
	start := time.Unix(100, 0)
	input := EvidenceInput{TreeHash: "tree", Contract: c, EnvironmentDigest: "env", RunnerIdentity: "runner", StartedAt: start, CompletedAt: start.Add(time.Second), Checks: []CheckResult{{ID: "required", Passed: true}, {ID: "optional", Passed: false, ExitCode: 1}}}
	good, err := NewEvidence(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		index  int
		code   int
		passed bool
	}{
		{"required nonzero marked pass", 0, 101, true},
		{"optional nonzero marked pass", 1, 124, true},
		{"optional zero marked failure", 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			badInput := input
			badInput.Checks = append([]CheckResult(nil), input.Checks...)
			badInput.Checks[tc.index].Passed = tc.passed
			badInput.Checks[tc.index].ExitCode = tc.code
			if _, err := NewEvidence(badInput); err == nil {
				t.Error("constructor accepted contradictory result")
			}
			bad := good
			bad.Checks = badInput.Checks
			a := Artifact{Version: ArtifactVersion, Contract: c, Evidence: bad}
			if err := a.Validate(); err == nil {
				t.Error("artifact accepted contradictory result")
			}
			raw, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParseArtifact(raw); err == nil {
				t.Error("parser accepted contradictory result")
			}
			if fresh, _, _ := bad.FreshFor("tree", c, "env"); fresh {
				t.Error("freshness accepted contradictory result")
			}
		})
	}
}
