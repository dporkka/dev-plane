package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	agentvaultclient "github.com/ai-dev-control-plane/api/internal/agentvault"
)

func TestAgentVaultTaskExportIsScopedAndOmitsFreeFormContent(t *testing.T) {
	const project = "11111111-1111-4111-8111-111111111111"
	const sensitive = "synthetic-secret-never-export"
	captures := make(chan string, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		encoded, _ := json.Marshal(payload)
		captures <- string(encoded)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	h := NewHandler(nil, slog.Default()).WithAgentVault(agentvaultclient.NewScopedClient(server.URL, "fixture-token", project, "factory"))
	task := Task{
		ID:           "33333333-3333-4333-8333-333333333333",
		ProjectID:    project,
		RepositoryID: "44444444-4444-4444-8444-444444444444",
		Title:        sensitive, Description: ptrForAgentVaultTest(sensitive),
		Spec:      json.RawMessage(`{"secret":"synthetic-secret-never-export"}`),
		CreatedAt: time.Now().UTC(),
	}
	h.logAgentVaultTaskCreated(t.Context(), task, "web")
	select {
	case body := <-captures:
		if strings.Contains(body, sensitive) || !strings.Contains(body, project) {
			t.Fatal("unsafe task receipt")
		}
	default:
		t.Fatal("expected a capture")
	}
	task.ProjectID = "22222222-2222-4222-8222-222222222222"
	h.logAgentVaultTaskCreated(t.Context(), task, "web")
	select {
	case <-captures:
		t.Fatal("foreign project reached capture endpoint")
	default:
	}
}

func ptrForAgentVaultTest(s string) *string { return &s }
