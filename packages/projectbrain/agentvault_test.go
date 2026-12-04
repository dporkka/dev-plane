package projectbrain

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func vaultBinding() AgentVaultBinding {
	return AgentVaultBinding{Repository: "repo-17", Project: "operator-project", AgentID: "worker-a", SessionID: "session-17"}
}

func vaultQuery() Query {
	return Query{Repository: "repo-17", Revision: "git-commit:abc", Objective: "qualify settlement"}
}

func vaultBundle() map[string]any {
	return map[string]any{
		"version": "1", "task": "qualify settlement", "project": "operator-project", "workspaceId": "operator-project", "agentId": "worker-a", "sessionId": "session-17",
		"tokenBudget": 2048, "estimatedTokens": 9,
		"items": []map[string]any{{"kind": "note", "id": "note-12", "content": "prior observation: check settlement", "estimatedTokens": 9, "provenance": map[string]any{"id": "proof-9", "sourceType": "note", "observedAt": "2026-12-01T00:00:00Z", "confidence": 1}}},
	}
}

func writeVaultResponse(t *testing.T, w http.ResponseWriter, bundle map[string]any) {
	t.Helper()
	raw, err := json.Marshal(bundle)
	if err != nil {
		t.Error(err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"content": []map[string]string{{"type": "text", "text": string(raw)}}}}); err != nil {
		t.Error(err)
	}
}

func TestAgentVaultSourceScopedMCPContract(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/" || r.Header.Get("X-AgentVault-Token") != "avc_fixture" {
			t.Error("incorrect MCP transport")
		}
		var req struct {
			JSONRPC string
			ID      int
			Method  string
			Params  struct {
				Name      string
				Arguments map[string]any
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		a := req.Params.Arguments
		if req.JSONRPC != "2.0" || req.ID != 1 || req.Method != "tools/call" || req.Params.Name != "agentvault.compile_context" || a["project"] != "operator-project" || a["workspace_id"] != "operator-project" || a["session_id"] != "session-17" || a["agent_id"] != "worker-a" || a["task"] != "qualify settlement" || a["token_budget"] != float64(2048) || a["max_items"] != float64(12) {
			t.Errorf("unexpected scoped request: %#v", req)
		}
		writeVaultResponse(t, w, vaultBundle())
	}))
	defer ts.Close()
	source, err := NewAgentVaultSource(ts.URL, "avc_fixture", vaultBinding())
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := NewCompiler(source).Compile(t.Context(), CompileRequest{Repository: "repo-17", Revision: "git-commit:abc", Objective: "qualify settlement"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkg.Facts) != 1 || len(pkg.Warnings) != 0 || pkg.Digest == "" {
		t.Fatalf("unexpected context package: %#v", pkg)
	}
	f := pkg.Facts[0]
	if f.Scope != ScopeRepository || f.Revision != "" || f.Relation != "reports_unverified_context" || f.Repository != "repo-17" || f.Object != "prior observation: check settlement" {
		t.Fatalf("incorrect evidence scope: %#v", f)
	}
	if len(f.Provenance) != 1 || f.Provenance[0].Confidence != 0 || !strings.Contains(f.Provenance[0].Reference, "note-12") || !strings.Contains(f.Provenance[0].Reference, "proof-9") || !strings.Contains(f.Provenance[0].Reference, "sha256=") {
		t.Fatalf("missing source identity or untrusted marker: %#v", f.Provenance)
	}
}

func TestAgentVaultSourceForeignRepositoryNeverCallsServer(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("foreign repository contacted vault") }))
	defer ts.Close()
	source, err := NewAgentVaultSource(ts.URL, "avc_fixture", vaultBinding())
	if err != nil {
		t.Fatal(err)
	}
	q := vaultQuery()
	q.Repository = "another-repo"
	if got, err := source.Facts(t.Context(), q); err == nil || len(got) != 0 {
		t.Fatalf("scope failed: %v %v", got, err)
	}
}

func TestAgentVaultSourceRejectsMismatchedAndExcessEvidence(t *testing.T) {
	cases := map[string]func(map[string]any){
		"project":       func(b map[string]any) { b["project"] = "foreign" },
		"workspace":     func(b map[string]any) { b["workspaceId"] = "foreign" },
		"session":       func(b map[string]any) { b["sessionId"] = "foreign" },
		"agent":         func(b map[string]any) { b["agentId"] = "foreign" },
		"task":          func(b map[string]any) { b["task"] = "foreign" },
		"budget":        func(b map[string]any) { b["estimatedTokens"] = 2049 },
		"version":       func(b map[string]any) { b["version"] = "2" },
		"invalid_count": func(b map[string]any) { b["estimatedTokens"] = 8 },
		"oversize":      func(b map[string]any) { b["items"].([]map[string]any)[0]["content"] = strings.Repeat("a", 8193) },
		"duplicate": func(b map[string]any) {
			items := b["items"].([]map[string]any)
			b["items"] = append(items, items[0])
			b["estimatedTokens"] = 18
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b := vaultBundle()
				mutate(b)
				writeVaultResponse(t, w, b)
			}))
			defer ts.Close()
			source, err := NewAgentVaultSource(ts.URL, "avc_fixture", vaultBinding())
			if err != nil {
				t.Fatal(err)
			}
			if got, err := source.Facts(t.Context(), vaultQuery()); err == nil || len(got) != 0 {
				t.Fatalf("bad bundle admitted: %v %v", got, err)
			}
		})
	}
}

func TestAgentVaultSourceDeniesRedirectAndMCPError(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect was followed") }))
	defer target.Close()
	for _, handler := range []http.HandlerFunc{
		func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
		},
		func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"Error: revoked avc_fixture"}]}}`))
		},
		func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"jsonrpc":"2.0","id":2,"error":{"code":-1,"message":"avc_fixture"}}`))
		},
		func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(strings.Repeat("x", 300000))) },
	} {
		ts := httptest.NewServer(handler)
		source, err := NewAgentVaultSource(ts.URL, "avc_fixture", vaultBinding())
		if err != nil {
			t.Fatal(err)
		}
		got, err := source.Facts(context.Background(), vaultQuery())
		ts.Close()
		if err == nil || len(got) != 0 || strings.Contains(err.Error(), "avc_fixture") {
			t.Fatalf("failure not sanitized: %v %v", got, err)
		}
	}
}

func TestAgentVaultSourceRejectsUnsafeConfiguration(t *testing.T) {
	for _, endpoint := range []string{"http://example.com:7777", "http://localhost:7777", "http://127.0.0.1:7777/capture", "http://user@127.0.0.1:7777", "http://127.0.0.1:7777/?x=y"} {
		if _, err := NewAgentVaultSource(endpoint, "avc_fixture", vaultBinding()); err == nil {
			t.Errorf("unsafe endpoint accepted: %s", endpoint)
		}
	}
	if _, err := NewAgentVaultSource("http://127.0.0.1:7777", "root-token", vaultBinding()); err == nil {
		t.Error("non-capability credential accepted")
	}
	b := vaultBinding()
	b.SessionID = ""
	if _, err := NewAgentVaultSource("http://127.0.0.1:7777", "avc_fixture", b); err == nil {
		t.Error("incomplete session binding accepted")
	}
}
