package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/ai-dev-control-plane/events"
)

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines int
}

func (d *deadlineRecorder) SetWriteDeadline(time.Time) error {
	d.deadlines++
	return nil
}

func TestEventPublisherDoesNotImplicitlyEnableWorkspaceEventSource(t *testing.T) {
	h := NewHandler(nil, nil).WithEventBus(&events.Bus{})
	if h.eventBus == nil {
		t.Fatal("general event publisher was not attached")
	}
	if h.workspaceEvents != nil {
		t.Fatal("workspace event source must be enabled only after WORKSPACES stream provisioning succeeds")
	}
}

type fakeWorkspaceEventSource struct {
	mu       sync.Mutex
	org      string
	after    uint64
	messages <-chan events.WorkspaceStreamMessage
	err      error
	stopped  int
}

func (f *fakeWorkspaceEventSource) SubscribeWorkspaceEvents(_ context.Context, org string, after uint64) (<-chan events.WorkspaceStreamMessage, func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.org, f.after = org, after
	if f.err != nil {
		return nil, nil, f.err
	}
	return f.messages, func() { f.mu.Lock(); f.stopped++; f.mu.Unlock() }, nil
}

func TestStreamWorkspaceEventsUsesJWTOrganizationAndResumesCursor(t *testing.T) {
	h, mock, cleanup := setupTest(t)
	defer cleanup()
	expectAuthorizeOrganization(mock, testOrgID)

	event := events.WorkspaceEvent{
		Protocol: events.WorkspaceEventProtocol, EventID: "evt-1",
		OrganizationID: testOrgID, WorkspaceID: "session-1", Backend: "herdr",
		Action: events.WorkspaceCreated, Label: "Adacavo",
		WorkingDirectory: "/home/private-user/private-repository",
		Status:           "ready", OccurredAt: "2026-12-06T20:00:00Z",
	}
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	messages := make(chan events.WorkspaceStreamMessage, 1)
	subject, _ := events.WorkspaceCreatedSubject(testOrgID)
	messages <- events.WorkspaceStreamMessage{Subject: subject, Sequence: 47, Data: data}
	close(messages)
	source := &fakeWorkspaceEventSource{messages: messages}
	h.WithWorkspaceEventSource(source)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/workspaces/events?organization_id=attacker-org", nil)
	req.Header.Set("Last-Event-ID", "46")
	req = req.WithContext(withTestUser(req.Context()))
	rec := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	h.StreamWorkspaceEvents(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if source.org != testOrgID {
		t.Fatalf("subscription organization = %q, want JWT org %q", source.org, testOrgID)
	}
	if source.after != 46 {
		t.Fatalf("resume cursor = %d, want 46", source.after)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "id: 47\nevent: workspace.created") {
		t.Fatalf("missing SSE event metadata: %s", body)
	}
	if !strings.Contains(body, "\"organization_id\":\"org-1\"") {
		t.Fatalf("missing tenant payload: %s", body)
	}
	if strings.Contains(body, "/home/private-user/private-repository") {
		t.Fatalf("absolute path leaked in SSE: %s", body)
	}
	if source.stopped != 1 {
		t.Fatalf("source stop calls = %d, want 1", source.stopped)
	}
	if rec.deadlines < 2 {
		t.Fatalf("write deadline was not refreshed before each SSE write; got %d", rec.deadlines)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStreamWorkspaceEventsRejectsCrossTenantPayload(t *testing.T) {
	h, mock, cleanup := setupTest(t)
	defer cleanup()
	expectAuthorizeOrganization(mock, testOrgID)

	event := events.WorkspaceEvent{
		Protocol: events.WorkspaceEventProtocol, EventID: "evt-cross",
		OrganizationID: "org-2", WorkspaceID: "session-2", Backend: "herdr",
		Action: events.WorkspaceCreated, OccurredAt: "2026-12-06T20:00:00Z",
	}
	data, _ := json.Marshal(event)
	messages := make(chan events.WorkspaceStreamMessage, 1)
	subject, _ := events.WorkspaceCreatedSubject(testOrgID)
	messages <- events.WorkspaceStreamMessage{Subject: subject, Sequence: 48, Data: data}
	close(messages)
	source := &fakeWorkspaceEventSource{messages: messages}
	h.WithWorkspaceEventSource(source)

	req := httptest.NewRequest(http.MethodGet, "/workspaces/events", nil)
	req = req.WithContext(withTestUser(req.Context()))
	rec := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	h.StreamWorkspaceEvents(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.deadlines == 0 {
		t.Fatal("SSE write deadline was not set")
	}
	if strings.Contains(rec.Body.String(), "evt-cross") || strings.Contains(rec.Body.String(), "org-2") {
		t.Fatalf("cross-tenant payload escaped: %s", rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStreamWorkspaceEventsRequiresAuthenticatedOrganization(t *testing.T) {
	t.Run("unauthenticated", func(t *testing.T) {
		h, mock, cleanup := setupTest(t)
		defer cleanup()
		source := &fakeWorkspaceEventSource{messages: make(chan events.WorkspaceStreamMessage)}
		h.WithWorkspaceEventSource(source)
		req := httptest.NewRequest(http.MethodGet, "/workspaces/events", nil)
		rec := httptest.NewRecorder()
		h.StreamWorkspaceEvents(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d", rec.Code)
		}
		if source.org != "" {
			t.Fatalf("NATS subscription occurred before authentication: %q", source.org)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("organization membership revoked", func(t *testing.T) {
		h, mock, cleanup := setupTest(t)
		defer cleanup()
		mock.ExpectQuery("SELECT EXISTS").WithArgs(testUserID, testOrgID).
			WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
		source := &fakeWorkspaceEventSource{messages: make(chan events.WorkspaceStreamMessage)}
		h.WithWorkspaceEventSource(source)
		req := httptest.NewRequest(http.MethodGet, "/workspaces/events", nil)
		req = req.WithContext(withTestUser(req.Context()))
		rec := httptest.NewRecorder()
		h.StreamWorkspaceEvents(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
		if source.org != "" {
			t.Fatalf("NATS subscription occurred after membership revocation: %q", source.org)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestStreamWorkspaceEventsRejectsInvalidResumeCursorAndUnavailableRelay(t *testing.T) {
	h, mock, cleanup := setupTest(t)
	defer cleanup()
	expectAuthorizeOrganization(mock, testOrgID)
	source := &fakeWorkspaceEventSource{messages: make(chan events.WorkspaceStreamMessage)}
	h.WithWorkspaceEventSource(source)
	req := httptest.NewRequest(http.MethodGet, "/workspaces/events", nil)
	req.Header.Set("Last-Event-ID", "-1")
	req = req.WithContext(withTestUser(req.Context()))
	rec := httptest.NewRecorder()
	h.StreamWorkspaceEvents(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid cursor status = %d", rec.Code)
	}
	if source.org != "" {
		t.Fatal("subscription created for invalid cursor")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	h2, mock2, cleanup2 := setupTest(t)
	defer cleanup2()
	expectAuthorizeOrganization(mock2, testOrgID)
	req2 := httptest.NewRequest(http.MethodGet, "/workspaces/events", nil)
	req2 = req2.WithContext(withTestUser(req2.Context()))
	rec2 := httptest.NewRecorder()
	h2.StreamWorkspaceEvents(rec2, req2)
	if rec2.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable relay status = %d", rec2.Code)
	}
	if err := mock2.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStreamWorkspaceEventsMapsExpiredOrCrossTenantCursorToBadRequest(t *testing.T) {
	h, mock, cleanup := setupTest(t)
	defer cleanup()
	expectAuthorizeOrganization(mock, testOrgID)
	source := &fakeWorkspaceEventSource{err: events.ErrWorkspaceCursorInvalid}
	h.WithWorkspaceEventSource(source)
	req := httptest.NewRequest(http.MethodGet, "/workspaces/events", nil)
	req.Header.Set("Last-Event-ID", "100")
	req = req.WithContext(withTestUser(req.Context()))
	rec := httptest.NewRecorder()
	h.StreamWorkspaceEvents(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSanitizeWorkspaceStreamMessageRejectsUnknownSubjectAndMalformedPayload(t *testing.T) {
	validOrgSubject, _ := events.WorkspaceCreatedSubject(testOrgID)
	for _, item := range []events.WorkspaceStreamMessage{
		{Subject: "workspaces.org-2.created", Sequence: 1, Data: []byte("{}")},
		{Subject: validOrgSubject, Sequence: 1, Data: []byte("not-json")},
		{Subject: validOrgSubject, Sequence: 0, Data: []byte("{}")},
		{Subject: validOrgSubject, Sequence: 2, Data: make([]byte, events.MaxWorkspaceEventBytes+1)},
	} {
		if _, _, err := sanitizeWorkspaceStreamMessage(testOrgID, item); err == nil {
			t.Errorf("invalid message unexpectedly accepted: %#v", item)
		}
	}
}
