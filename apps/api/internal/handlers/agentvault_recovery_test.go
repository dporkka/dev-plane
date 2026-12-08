package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	agentvaultclient "github.com/ai-dev-control-plane/api/internal/agentvault"
	"github.com/ai-dev-control-plane/api/internal/auth"
	"github.com/ai-dev-control-plane/api/internal/capability"
	"github.com/ai-dev-control-plane/policies"
	"github.com/go-chi/chi/v5"
)

func TestRecoveryRouteRequiresExplicitPolicyAndAuthenticatedAdmin(t *testing.T) {
	const task = "33333333-3333-4333-8333-333333333333"
	const actor = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	const org = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const project = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name, role    string
		effect        policies.Effect
		auth, belongs bool
		want          int
	}{
		{"anonymous", "owner", policies.EffectAllow, false, false, 401},
		{"member", "member", policies.EffectAllow, true, false, 403},
		{"foreign", "owner", policies.EffectAllow, true, false, 404},
		{"deny", "owner", policies.EffectDeny, true, true, 403},
		{"ask", "owner", policies.EffectAsk, true, true, 423},
		{"admin-only", "owner", policies.EffectAdminOnly, true, true, 423},
		{"allow", "owner", policies.EffectAllow, true, true, 202},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, mock, cleanup := setupTest(t)
			defer cleanup()
			h.WithAgentVault(agentvaultclient.NewScopedClient("http://127.0.0.1:1", "fixture-token", project, "factory"))
			h.WithCapabilityKernel(capability.NewKernel(policies.NewEngine([]policies.Policy{{Name: "fixture", ResourceType: "task", Action: "recover_agentvault", Effect: tc.effect}}), nil, nil, h.logger))
			if tc.auth && tc.role != "member" {
				rowOrg := org
				if !tc.belongs {
					rowOrg = project
				}
				mock.ExpectQuery("SELECT p.organization_id").WithArgs(task).WillReturnRows(sqlmock.NewRows([]string{"organization_id"}).AddRow(rowOrg))
			}
			if tc.want == 202 {
				mock.ExpectBegin()
				mock.ExpectExec("UPDATE agentvault_outbox").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("INSERT INTO audit_logs").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			router := chi.NewRouter()
			router.Post("/tasks/{id}/agentvault/recover", h.RecoverAgentVaultReceipt)
			req := httptest.NewRequest(http.MethodPost, "/tasks/"+task+"/agentvault/recover", strings.NewReader(""))
			if tc.auth {
				req = req.WithContext(auth.WithUser(req.Context(), &auth.Claims{UserID: actor, OrgID: org, Role: tc.role}))
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status %d want %d: %s", w.Code, tc.want, w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
