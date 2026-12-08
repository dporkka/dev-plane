package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-chi/chi/v5"
)

func TestModelUsageReport(t *testing.T) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	until := from.Add(24 * time.Hour)
	for _, tc := range []struct {
		name, role, org, query         string
		status                         int
		auth, allowed, report, dbError bool
	}{
		{"unauthenticated", "", "org-1", "", 401, false, false, false, false},
		{"foreign", "admin", "org-other", "", 404, true, false, false, false},
		{"member", "member", "org-1", "", 403, true, true, false, false},
		{"invalid", "admin", "org-1", "?from=nope", 400, true, true, false, false},
		{"half window", "admin", "org-1", "?from=2026-12-01T00:00:00Z", 400, true, true, false, false},
		{"reverse", "admin", "org-1", "?from=2026-12-02T00:00:00Z&until=2026-12-01T00:00:00Z", 400, true, true, false, false},
		{"too broad", "admin", "org-1", "?from=2020-01-01T00:00:00Z&until=2026-12-01T00:00:00Z", 400, true, true, false, false},
		{"owner report", "owner", "org-1", "?from=2026-12-01T00:00:00Z&until=2026-12-02T00:00:00Z", 200, true, true, true, false},
		{"unavailable", "admin", "org-1", "?from=2026-12-01T00:00:00Z&until=2026-12-02T00:00:00Z", 503, true, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, m, cleanup := setupTest(t)
			defer cleanup()
			if tc.auth {
				m.ExpectQuery("SELECT EXISTS").WithArgs(testUserID, tc.org).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(tc.allowed))
			}
			if tc.report {
				expectation := m.ExpectQuery("SELECT mu.provider, mu.model").WithArgs(tc.org, from, until)
				if tc.dbError {
					expectation.WillReturnError(http.ErrServerClosed)
				} else {
					expectation.WillReturnRows(sqlmock.NewRows([]string{"provider", "model", "calls", "input", "output", "total", "cost"}).AddRow("openai", "luna", 2, 150, 30, 180, 0.25))
				}
			}
			router := chi.NewRouter()
			router.Get("/organizations/{orgID}/model-usage", h.GetModelUsage)
			req := httptest.NewRequest("GET", "/organizations/"+tc.org+"/model-usage"+tc.query, nil)
			if tc.auth {
				req = req.WithContext(withRole(req.Context(), tc.role))
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("status=%d want %d body=%s", rec.Code, tc.status, rec.Body.String())
			}
			if tc.status == 200 {
				var body struct {
					Rows []struct {
						Provider, Model string
						Total           int64 `json:"total_tokens"`
					} `json:"rows"`
					Source string `json:"source"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if len(body.Rows) != 1 || body.Rows[0].Total != 180 || body.Source != "recorded_legacy" {
					t.Fatalf("response=%s", rec.Body.String())
				}
			}
			if err := m.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
