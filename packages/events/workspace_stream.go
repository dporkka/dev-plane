package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/nats-io/nats.go"
)

// WorkspaceStreamMessage is a tenant-filtered JetStream observation delivered
// to an authenticated server-side consumer. Sequence is the stream cursor.
const (
	// MaxWorkspaceEventBytes bounds both persisted event size and relay copies.
	MaxWorkspaceEventBytes = 32 * 1024
	workspaceStreamBuffer  = 128
)

type WorkspaceStreamMessage struct {
	Subject  string
	Sequence uint64
	Data     []byte
}

// ErrWorkspaceCursorInvalid identifies a missing, expired, or cross-tenant cursor.
var ErrWorkspaceCursorInvalid = errors.New("workspace event cursor is invalid for this organization")

func validateWorkspaceCursor(organizationID, subject string, data []byte) error {
	if _, err := WorkspaceEventSubjectPattern(organizationID); err != nil {
		return err
	}
	created, _ := WorkspaceCreatedSubject(organizationID)
	closed, _ := WorkspaceClosedSubject(organizationID)
	agent, _ := WorkspaceAgentStateSubject(organizationID)
	switch subject {
	case created, closed:
		var event WorkspaceEvent
		if err := json.Unmarshal(data, &event); err != nil {
			return ErrWorkspaceCursorInvalid
		}
		if err := event.Validate(); err != nil {
			return ErrWorkspaceCursorInvalid
		}
		if event.OrganizationID != organizationID || (subject == created && event.Action != WorkspaceCreated) || (subject == closed && event.Action != WorkspaceClosed) {
			return ErrWorkspaceCursorInvalid
		}
	case agent:
		var event WorkspaceAgentStateEvent
		if err := json.Unmarshal(data, &event); err != nil {
			return ErrWorkspaceCursorInvalid
		}
		if err := event.Validate(); err != nil {
			return ErrWorkspaceCursorInvalid
		}
		if event.OrganizationID != organizationID {
			return ErrWorkspaceCursorInvalid
		}
	default:
		return ErrWorkspaceCursorInvalid
	}
	return nil
}

// SubscribeWorkspaceEvents creates a non-durable, per-connection consumer for
// exactly one tenant. A cursor resumes from the next JetStream stream sequence;
// zero replays the currently retained 30-day history. Bounded buffering fails
// closed on slow clients so the caller can reconnect by the last delivered cursor.
func (b *Bus) SubscribeWorkspaceEvents(ctx context.Context, organizationID string, afterSequence uint64) (<-chan WorkspaceStreamMessage, func(), error) {
	subject, err := WorkspaceEventSubjectPattern(organizationID)
	if err != nil {
		return nil, nil, fmt.Errorf("derive workspace subscription subject: %w", err)
	}

	consumerCtx, cancelContext := context.WithCancel(ctx)
	out := make(chan WorkspaceStreamMessage, workspaceStreamBuffer)
	var mu sync.RWMutex
	stopped := false
	var once sync.Once

	subOpts := []nats.SubOpt{nats.BindStream(StreamWorkspaces), nats.AckNone()}
	if afterSequence == 0 {
		subOpts = append(subOpts, nats.DeliverAll())
	} else {
		if afterSequence == ^uint64(0) {
			cancelContext()
			return nil, nil, ErrWorkspaceCursorInvalid
		}
		cursor, err := b.js.GetMsg(StreamWorkspaces, afterSequence)
		if err != nil {
			cancelContext()
			return nil, nil, fmt.Errorf("%w: %v", ErrWorkspaceCursorInvalid, err)
		}
		if err := validateWorkspaceCursor(organizationID, cursor.Subject, cursor.Data); err != nil {
			cancelContext()
			return nil, nil, err
		}
		subOpts = append(subOpts, nats.StartSequence(afterSequence+1))
	}

	sub, err := b.js.Subscribe(subject, func(msg *nats.Msg) {
		mu.RLock()
		if stopped {
			mu.RUnlock()
			return
		}
		meta, metaErr := msg.Metadata()
		if metaErr != nil {
			mu.RUnlock()
			cancelContext()
			return
		}
		if len(msg.Data) > MaxWorkspaceEventBytes {
			mu.RUnlock()
			cancelContext()
			return
		}
		item := WorkspaceStreamMessage{
			Subject:  msg.Subject,
			Sequence: meta.Sequence.Stream,
			Data:     append([]byte(nil), msg.Data...),
		}
		select {
		case out <- item:
			mu.RUnlock()
		case <-consumerCtx.Done():
			mu.RUnlock()
		default:
			// Do not silently drop an event and leave the consumer believing
			// its stream is contiguous. End the connection; reconnect by cursor.
			mu.RUnlock()
			cancelContext()
		}
	}, subOpts...)
	if err != nil {
		cancelContext()
		return nil, nil, fmt.Errorf("subscribe to tenant workspace events: %w", err)
	}

	done := make(chan struct{})
	go func() {
		<-consumerCtx.Done()
		mu.Lock()
		stopped = true
		mu.Unlock()
		_ = sub.Unsubscribe()
		mu.Lock()
		close(out)
		mu.Unlock()
		close(done)
	}()

	stop := func() {
		once.Do(cancelContext)
		<-done
	}
	return out, stop, nil
}
