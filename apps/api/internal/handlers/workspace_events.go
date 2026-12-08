package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/api/internal/authz"
	"github.com/ai-dev-control-plane/api/internal/respond"
	"github.com/ai-dev-control-plane/events"
)

// StreamWorkspaceEvents exposes only the authenticated user's own organization
// events. The client cannot choose an organization with a query or path value.
func (h *Handler) StreamWorkspaceEvents(w http.ResponseWriter, r *http.Request) {
	user, ok := authz.RequireUser(w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(user.OrgID) == "" {
		respond.Error(w, http.StatusForbidden, errors.New("organization membership required"))
		return
	}
	if err := authz.AuthorizeOrganization(r.Context(), h.db, user, user.OrgID); err != nil {
		respond.Error(w, http.StatusForbidden, errors.New("organization membership required"))
		return
	}
	if h.workspaceEvents == nil {
		respond.Error(w, http.StatusServiceUnavailable, errors.New("workspace event relay unavailable"))
		return
	}

	var after uint64
	if raw := strings.TrimSpace(r.Header.Get("Last-Event-ID")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || parsed == 0 {
			respond.Error(w, http.StatusBadRequest, errors.New("Last-Event-ID must be a positive stream sequence"))
			return
		}
		after = parsed
	}

	stream, stop, err := h.workspaceEvents.SubscribeWorkspaceEvents(r.Context(), user.OrgID, after)
	if err != nil {
		if errors.Is(err, events.ErrWorkspaceCursorInvalid) {
			respond.Error(w, http.StatusBadRequest, errors.New("Last-Event-ID is expired or does not belong to this organization"))
			return
		}
		respond.Error(w, http.StatusServiceUnavailable, errors.New("workspace event relay unavailable"))
		return
	}
	defer stop()

	flusher, ok := w.(http.Flusher)
	if !ok {
		respond.Error(w, http.StatusInternalServerError, errors.New("streaming is not supported"))
		return
	}
	if err := refreshWorkspaceSSEWriteDeadline(w); err != nil {
		respond.Error(w, http.StatusInternalServerError, errors.New("streaming write deadlines are not supported"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "private, no-cache, no-store, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Add("Vary", "Authorization")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, "retry: 3000\nevent: ready\ndata: {\"live\":true,\"resumable\":true}\n\n")
	flusher.Flush()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if err := refreshWorkspaceSSEWriteDeadline(w); err != nil {
				return
			}
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case item, open := <-stream:
			if !open {
				return
			}
			payload, eventName, err := sanitizeWorkspaceStreamMessage(user.OrgID, item)
			if err != nil {
				// Stop rather than forwarding an invalid or cross-tenant event.
				return
			}
			if err := refreshWorkspaceSSEWriteDeadline(w); err != nil {
				return
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", item.Sequence, eventName, payload); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func sanitizeWorkspaceStreamMessage(organizationID string, item events.WorkspaceStreamMessage) ([]byte, string, error) {
	if len(item.Data) > events.MaxWorkspaceEventBytes {
		return nil, "", errors.New("workspace event exceeds the relay payload limit")
	}
	if item.Sequence == 0 {
		return nil, "", errors.New("workspace event sequence is missing")
	}
	switch item.Subject {
	case subjectForLifecycle(organizationID, events.WorkspaceCreated):
		var event events.WorkspaceEvent
		if err := json.Unmarshal(item.Data, &event); err != nil {
			return nil, "", err
		}
		if err := event.Validate(); err != nil {
			return nil, "", err
		}
		if event.OrganizationID != organizationID || event.Action != events.WorkspaceCreated {
			return nil, "", errors.New("workspace event tenant or subject mismatch")
		}
		event.WorkingDirectory = ""
		payload, err := json.Marshal(event)
		return payload, "workspace.created", err
	case subjectForLifecycle(organizationID, events.WorkspaceClosed):
		var event events.WorkspaceEvent
		if err := json.Unmarshal(item.Data, &event); err != nil {
			return nil, "", err
		}
		if err := event.Validate(); err != nil {
			return nil, "", err
		}
		if event.OrganizationID != organizationID || event.Action != events.WorkspaceClosed {
			return nil, "", errors.New("workspace event tenant or subject mismatch")
		}
		event.WorkingDirectory = ""
		payload, err := json.Marshal(event)
		return payload, "workspace.closed", err
	case subjectForAgentState(organizationID):
		var event events.WorkspaceAgentStateEvent
		if err := json.Unmarshal(item.Data, &event); err != nil {
			return nil, "", err
		}
		if err := event.Validate(); err != nil {
			return nil, "", err
		}
		if event.OrganizationID != organizationID {
			return nil, "", errors.New("workspace agent event tenant mismatch")
		}
		payload, err := json.Marshal(event)
		return payload, "workspace.agent.state", err
	default:
		return nil, "", errors.New("workspace event subject is not permitted")
	}
}

func subjectForLifecycle(orgID, action string) string {
	switch action {
	case events.WorkspaceCreated:
		subject, _ := events.WorkspaceCreatedSubject(orgID)
		return subject
	case events.WorkspaceClosed:
		subject, _ := events.WorkspaceClosedSubject(orgID)
		return subject
	default:
		return ""
	}
}

func subjectForAgentState(orgID string) string {
	subject, _ := events.WorkspaceAgentStateSubject(orgID)
	return subject
}

// refreshWorkspaceSSEWriteDeadline renews the server's bounded write deadline
// for every heartbeat and event. This prevents the API's 30-second global
// WriteTimeout from terminating a healthy long-lived SSE connection.
func refreshWorkspaceSSEWriteDeadline(w http.ResponseWriter) error {
	return http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Second))
}
