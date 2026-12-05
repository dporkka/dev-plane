package agentvault

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestScopedCaptureRequiresBoundAcknowledgement(t *testing.T) {
	key := "dev-plane:task:" + taskID + ":created"
	path := fmt.Sprintf("00-inbox/ext_%x.md", sha256.Sum256([]byte(key)))
	for _, tc := range []struct {
		name        string
		status      int
		media, body string
		want        bool
	}{
		{"empty", 200, "application/json", "", false},
		{"html", 200, "text/html", "<html>ok</html>", false},
		{"unbound", 200, "application/json", `{"path":"00-inbox/other.md"}`, false},
		{"duplicate", 200, "application/json", fmt.Sprintf(`{"path":"wrong","path":%q}`, path), false},
		{"nullflag", 200, "application/json", fmt.Sprintf(`{"path":%q,"idempotent":null}`, path), false},
		{"trailing", 200, "application/json", fmt.Sprintf(`{"path":%q}{}`, path), false},
		{"oversize", 200, "application/json", fmt.Sprintf(`{"path":%q}`, path) + strings.Repeat(" ", 9000), false},
		{"wrongstatus", 202, "application/json", fmt.Sprintf(`{"path":%q}`, path), false},
		{"new", 200, "application/json", fmt.Sprintf(`{"path":%q}`, path), true},
		{"replay", 200, "application/json; charset=utf-8", fmt.Sprintf(`{"path":%q,"idempotent":true}`, path), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.media)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client := NewScopedClient(server.URL, "fixture-token", projectA, "factory")
			err := client.LogTaskCreated(t.Context(), fixtureReceipt(time.Now()))
			if (err == nil) != tc.want {
				t.Fatalf("ack accepted=%v, want %v", err == nil, tc.want)
			}
		})
	}
}
