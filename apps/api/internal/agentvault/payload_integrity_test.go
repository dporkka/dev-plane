package agentvault

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIntegrityClientDoesNotDowngrade(t *testing.T) {
	for _, mode := range []string{"correct", "missing", "wrong", "duplicate", "null"} {
		t.Run(mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-AgentVault-Receipt") != "sha256-v1" {
					t.Error("missing protocol request")
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				digest := fmt.Sprintf("%x", sha256.Sum256(body))
				if mode == "wrong" {
					digest = strings.Repeat("0", 64)
				}
				path := keyedCapturePath("dev-plane:task:" + taskID + ":created")
				reply := fmt.Sprintf(`{"path":%q,"payload_sha256":%q}`, path, digest)
				switch mode {
				case "missing":
					reply = fmt.Sprintf(`{"path":%q}`, path)
				case "duplicate":
					reply = fmt.Sprintf(`{"path":%q,"payload_sha256":%q,"payload_sha256":%q}`, path, digest, digest)
				case "null":
					reply = fmt.Sprintf(`{"path":%q,"payload_sha256":null}`, path)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(reply))
			}))
			defer srv.Close()
			client := NewIntegrityScopedClient(srv.URL, "fixture-token", projectA, "factory")
			err := client.LogTaskCreated(t.Context(), fixtureReceipt(time.Now()))
			if (err == nil) != (mode == "correct") {
				t.Fatalf("mode=%s error=%v", mode, err)
			}
		})
	}
}
