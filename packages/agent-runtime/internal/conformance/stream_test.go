package conformance

import (
	"testing"

	ar "github.com/ai-dev-control-plane/agent-runtime"
)

func successfulStream() []ar.Event {
	return []ar.Event{
		{Sequence: 1, Type: ar.EventTypeTurnStarted, ThreadID: "thread", TurnID: "turn", Status: ar.TurnStatusRunning},
		{Sequence: 2, Type: ar.EventTypeItemStarted, ThreadID: "thread", TurnID: "turn", Item: &ar.Item{ID: "item", ThreadID: "thread", TurnID: "turn", Type: ar.ItemTypeMessage, Status: ar.ItemStatusRunning}},
		{Sequence: 3, Type: ar.EventTypeItemCompleted, ThreadID: "thread", TurnID: "turn", Item: &ar.Item{ID: "item", ThreadID: "thread", TurnID: "turn", Type: ar.ItemTypeMessage, Status: ar.ItemStatusCompleted}},
		{Sequence: 4, Type: ar.EventTypeTurnCompleted, ThreadID: "thread", TurnID: "turn", Status: ar.TurnStatusCompleted},
	}
}
func TestSuccessfulFixture(t *testing.T) {
	if err := CheckSuccessfulTurn(successfulStream(), "thread"); err != nil {
		t.Fatal(err)
	}
}
func TestRejectInvalidSuccessfulFixtures(t *testing.T) {
	cases := []struct {
		name   string
		mutate func([]ar.Event) []ar.Event
	}{
		{"empty", func(e []ar.Event) []ar.Event { return nil }},
		{"truncated", func(e []ar.Event) []ar.Event { return e[:3] }},
		{"wrong thread", func(e []ar.Event) []ar.Event { e[1].ThreadID = "other"; return e }},
		{"wrong turn", func(e []ar.Event) []ar.Event { e[1].TurnID = "other"; return e }},
		{"wrong item ownership", func(e []ar.Event) []ar.Event { e[1].Item.ThreadID = "other"; return e }},
		{"sequence gap", func(e []ar.Event) []ar.Event { e[2].Sequence = 5; return e }},
		{"duplicate terminal", func(e []ar.Event) []ar.Event { return append(e, e[3]) }},
		{"failed terminal", func(e []ar.Event) []ar.Event {
			e[3].Type = ar.EventTypeTurnFailed
			e[3].Status = ar.TurnStatusFailed
			return e
		}},
		{"not started", func(e []ar.Event) []ar.Event { e[0].Type = ar.EventTypeTurnStatus; return e }},
		{"missing turn", func(e []ar.Event) []ar.Event { e[0].TurnID = ""; return e }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := CheckSuccessfulTurn(tc.mutate(successfulStream()), "thread"); err == nil {
				t.Fatal("invalid stream accepted")
			}
		})
	}
}
