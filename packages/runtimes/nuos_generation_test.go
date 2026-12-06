package runtimes

import (
	"reflect"
	"strings"
	"testing"
)

func TestNuOSGenerationTransitions(t *testing.T) {
	old := strings.Repeat("a", 64)
	next := strings.Repeat("b", 64)
	initial := NuOSGenerationState{Revision: 1, Confirmed: old}
	staged, err := PlanNuOSGenerationTransition(initial, NuOSGenerationRequest{ExpectedRevision: 1, Action: "stage", Candidate: next})
	if err != nil || staged.ExecutionAuthorized || staged.Next.Revision != 2 || staged.Next.Confirmed != old || staged.Next.Pending != next || staged.Next.Booted {
		t.Fatalf("stage: %+v %v", staged, err)
	}
	booted, err := PlanNuOSGenerationTransition(staged.Next, NuOSGenerationRequest{ExpectedRevision: 2, Action: "observe-boot", Candidate: next})
	if err != nil || booted.ExecutionAuthorized || !booted.Next.Booted || booted.Next.Revision != 3 {
		t.Fatalf("boot: %+v %v", booted, err)
	}
	confirmed, err := PlanNuOSGenerationTransition(booted.Next, NuOSGenerationRequest{ExpectedRevision: 3, Action: "confirm", Candidate: next, Healthy: true})
	if err != nil || confirmed.ExecutionAuthorized || confirmed.Next.Confirmed != next || confirmed.Next.Pending != "" || confirmed.Next.Booted || confirmed.Next.Revision != 4 {
		t.Fatalf("confirm: %+v %v", confirmed, err)
	}
	rolled, err := PlanNuOSGenerationTransition(booted.Next, NuOSGenerationRequest{ExpectedRevision: 3, Action: "rollback", Candidate: next})
	if err != nil || rolled.ExecutionAuthorized || rolled.Next.Confirmed != old || rolled.Next.Pending != "" || rolled.Next.Booted || rolled.Next.Revision != 4 {
		t.Fatalf("rollback: %+v %v", rolled, err)
	}
	aborted, err := PlanNuOSGenerationTransition(staged.Next, NuOSGenerationRequest{ExpectedRevision: 2, Action: "rollback", Candidate: next})
	if err != nil || aborted.Next.Confirmed != old || aborted.Next.Pending != "" || aborted.ExecutionAuthorized {
		t.Fatalf("interrupted stage: %+v %v", aborted, err)
	}
}

func TestNuOSGenerationRejectsInvalidTransitions(t *testing.T) {
	old := strings.Repeat("a", 64)
	next := strings.Repeat("b", 64)
	third := strings.Repeat("c", 64)
	idle := NuOSGenerationState{Revision: 1, Confirmed: old}
	staged := NuOSGenerationState{Revision: 2, Confirmed: old, Pending: next}
	booted := NuOSGenerationState{Revision: 3, Confirmed: old, Pending: next, Booted: true}
	cases := []struct {
		name  string
		state NuOSGenerationState
		req   NuOSGenerationRequest
	}{
		{"stale", staged, NuOSGenerationRequest{ExpectedRevision: 1, Action: "observe-boot", Candidate: next}},
		{"same candidate", idle, NuOSGenerationRequest{ExpectedRevision: 1, Action: "stage", Candidate: old}},
		{"wrong candidate", booted, NuOSGenerationRequest{ExpectedRevision: 3, Action: "confirm", Candidate: third, Healthy: true}},
		{"unhealthy", booted, NuOSGenerationRequest{ExpectedRevision: 3, Action: "confirm", Candidate: next}},
		{"not booted", staged, NuOSGenerationRequest{ExpectedRevision: 2, Action: "confirm", Candidate: next, Healthy: true}},
		{"replace pending", staged, NuOSGenerationRequest{ExpectedRevision: 2, Action: "stage", Candidate: third}},
		{"duplicate boot", booted, NuOSGenerationRequest{ExpectedRevision: 3, Action: "observe-boot", Candidate: next}},
		{"rollback idle", idle, NuOSGenerationRequest{ExpectedRevision: 1, Action: "rollback", Candidate: next}},
		{"bad digest", idle, NuOSGenerationRequest{ExpectedRevision: 1, Action: "stage", Candidate: "../bad"}},
		{"unknown action", idle, NuOSGenerationRequest{ExpectedRevision: 1, Action: "activate", Candidate: next}},
		{"malformed state", NuOSGenerationState{Revision: 1, Confirmed: old, Booted: true}, NuOSGenerationRequest{ExpectedRevision: 1, Action: "stage", Candidate: next}},
		{"overflow", NuOSGenerationState{Revision: ^uint64(0), Confirmed: old}, NuOSGenerationRequest{ExpectedRevision: ^uint64(0), Action: "stage", Candidate: next}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlanNuOSGenerationTransition(tc.state, tc.req)
			if err == nil || !reflect.DeepEqual(got, NuOSGenerationPlan{}) {
				t.Fatalf("invalid transition: %+v %v", got, err)
			}
		})
	}
}
