// Package conformance contains test-fixture checks, not runtime admission.
package conformance

import (
	"fmt"
	"strings"

	ar "github.com/ai-dev-control-plane/agent-runtime"
)

// CheckSuccessfulTurn checks a complete successful, single-turn fixture stream.
func CheckSuccessfulTurn(events []ar.Event, thread string) error {
	if len(events) < 2 || strings.TrimSpace(thread) == "" {
		return fmt.Errorf("incomplete fixture")
	}
	first := events[0]
	if first.Type != ar.EventTypeTurnStarted || first.Status != ar.TurnStatusRunning || strings.TrimSpace(first.TurnID) == "" {
		return fmt.Errorf("missing initial turn")
	}
	last := events[len(events)-1]
	if last.Type != ar.EventTypeTurnCompleted || last.Status != ar.TurnStatusCompleted {
		return fmt.Errorf("missing successful terminal")
	}
	for i, e := range events {
		if e.Sequence != int64(i+1) || e.ThreadID != thread || e.TurnID != first.TurnID {
			return fmt.Errorf("event %d: sequence or ownership mismatch", i)
		}
		if i > 0 && e.Type == ar.EventTypeTurnStarted {
			return fmt.Errorf("event %d: duplicate start", i)
		}
		if i < len(events)-1 && (e.Type == ar.EventTypeTurnCompleted || e.Type == ar.EventTypeTurnFailed) {
			return fmt.Errorf("event %d: premature terminal", i)
		}
		if e.Item != nil {
			if err := e.Item.Validate(); err != nil {
				return fmt.Errorf("event %d: %w", i, err)
			}
			if e.Item.ThreadID != thread || e.Item.TurnID != first.TurnID {
				return fmt.Errorf("event %d: item ownership mismatch", i)
			}
		}
		switch e.Type {
		case ar.EventTypeItemStarted, ar.EventTypeItemCompleted, ar.EventTypeItemFailed:
			if e.Item == nil {
				return fmt.Errorf("event %d: missing item", i)
			}
		}
	}
	return nil
}
