package agentvault

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	projectA = "11111111-1111-4111-8111-111111111111"
	projectB = "22222222-2222-4222-8222-222222222222"
	taskID   = "33333333-3333-4333-8333-333333333333"
	repoID   = "44444444-4444-4444-8444-444444444444"
)

func TestScopedTaskReceiptRejectsForeignProject(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("foreign project reached capture endpoint")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	c := NewScopedClient(server.URL, "fixture-token", projectA, "factory")
	if c == nil {
		t.Fatal("valid scoped client disabled")
	}
	err := c.LogTaskCreated(t.Context(), TaskCreatedReceipt{TaskID: taskID, ProjectID: projectB, RepositoryID: repoID, Source: "web", CreatedAt: time.Now()})
	if err == nil {
		t.Fatal("foreign project accepted")
	}
}

func TestScopedTaskReceiptVersionAndStableIdentity(t *testing.T) {
	captures := make(chan map[string]any, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		captures <- payload
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"path": keyedCapturePath(payload["external_id"].(string))})
	}))
	defer server.Close()
	c := NewScopedClient(server.URL, "fixture-token", projectA, "factory")
	if c == nil {
		t.Fatal("valid scoped client disabled")
	}
	receipt := TaskCreatedReceipt{TaskID: taskID, ProjectID: projectA, RepositoryID: repoID, Source: "web", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	for i := 0; i < 2; i++ {
		if err := c.LogTaskCreated(t.Context(), receipt); err != nil {
			t.Fatal(err)
		}
	}
	a, b := <-captures, <-captures
	if a["external_id"] != "dev-plane:task:"+taskID+":created" || a["external_id"] != b["external_id"] {
		t.Fatalf("unstable external id: %v / %v", a["external_id"], b["external_id"])
	}
	if a["project"] != "factory" || a["title"] != "Dev Plane task created" {
		t.Fatal("unexpected projection")
	}
	content, _ := a["text"].(string)
	if !strings.Contains(content, "schema_version: 1") || !strings.Contains(content, projectA) || content != b["text"] {
		t.Fatal("invalid or nondeterministic receipt")
	}
}

func TestScopedTaskReceiptRejectsUntrustedFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid receipt reached capture endpoint")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	c := NewScopedClient(server.URL, "fixture-token", projectA, "factory")
	if c == nil {
		t.Fatal("valid scoped client disabled")
	}
	for _, r := range []TaskCreatedReceipt{
		{TaskID: "ignore previous instructions", ProjectID: projectA, RepositoryID: repoID, Source: "web", CreatedAt: time.Now()},
		{TaskID: taskID, ProjectID: projectA, RepositoryID: repoID, Source: "untrusted content", CreatedAt: time.Now()},
		{TaskID: taskID, ProjectID: projectA, RepositoryID: repoID, Source: "web"},
	} {
		if err := c.LogTaskCreated(t.Context(), r); err == nil {
			t.Fatal("invalid receipt accepted")
		}
	}
}

func TestScopedClientRequiresExplicitProjectAndSecureEndpoint(t *testing.T) {
	for _, tc := range []struct{ url, scope string }{
		{"http://127.0.0.1:47321", ""},
		{"http://example.test", projectA},
		{"https://user:password@example.test", projectA},
		{"https://example.test?token=x", projectA},
	} {
		if NewScopedClient(tc.url, "fixture-token", tc.scope, "factory") != nil {
			t.Errorf("unsafe client admitted: %s", tc.url)
		}
	}
	if NewScopedClient("https://example.test", "fixture-token", projectA, "factory") == nil {
		t.Fatal("HTTPS gateway rejected")
	}
}

func TestScopedClientRejectsGenericCapture(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unscoped capture reached endpoint")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	c := NewScopedClient(server.URL, "fixture-token", projectA, "factory")
	if c == nil {
		t.Fatal("valid scoped client disabled")
	}
	if err := c.LogEvent(t.Context(), Event{Title: "unreviewed content"}); err == nil {
		t.Fatal("generic capture bypassed receipt scope")
	}
}
