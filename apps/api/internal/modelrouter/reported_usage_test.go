package modelrouter

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProviderReportedUsagePreservesActualModelAndSubsets(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "synthetic-test-key")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"provider-call-1","model":"actual-model-2026","choices":[{"message":{"content":"done"}}],"usage":{"prompt_tokens":1000,"completion_tokens":200,"total_tokens":1200,"prompt_tokens_details":{"cached_tokens":800},"completion_tokens_details":{"reasoning_tokens":100}}}`)
	}))
	defer srv.Close()
	p := NewOpenAIProvider()
	p.baseURL = srv.URL
	p.client = srv.Client()
	router := NewRouter(nil, p)
	res, err := router.RouteCall(context.Background(), CallRequest{TaskType: TaskTypeCode, Difficulty: DifficultyEasy, Messages: []Message{{Role: "user", Content: "test"}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.ReportedModel != "actual-model-2026" || res.RequestedModel == "" || res.ReportedProvider != "openai" || res.ProviderRequestID != "provider-call-1" {
		t.Fatalf("attribution=%+v", res)
	}
	u := res.ReportedUsage
	if u == nil || u.InputTokens == nil || *u.InputTokens != 1000 || u.OutputTokens == nil || *u.OutputTokens != 200 || u.CachedInputTokens == nil || *u.CachedInputTokens != 800 || u.ReasoningTokens == nil || *u.ReasoningTokens != 100 || u.TotalTokens == nil || *u.TotalTokens != 1200 {
		t.Fatalf("usage=%+v", u)
	}
	if res.UsageStatus != "reported" {
		t.Fatalf("status=%s", res.UsageStatus)
	}
}
func TestReportedUsageMissingZeroAndInvalid(t *testing.T) {
	for _, tc := range []struct {
		raw, status string
		cache       *int
	}{
		{"", "missing", nil},
		{"{}", "missing", nil},
		{`{"prompt_tokens":0,"completion_tokens":0,"prompt_tokens_details":{"cached_tokens":0}}`, "reported", new(int)},
		{`{"prompt_tokens":4,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":5}}`, "invalid", nil},
		{`{"prompt_tokens":4,"completion_tokens":2,"completion_tokens_details":{"reasoning_tokens":3}}`, "invalid", nil},
		{`{"prompt_tokens":4,"completion_tokens":2,"total_tokens":5}`, "invalid", nil},
		{`{"prompt_tokens":-1}`, "invalid", nil},
		{`{"prompt_tokens":4294967296}`, "invalid", nil},
		{`{"prompt_tokens":1.5}`, "invalid", nil},
		{`{"prompt_tokens":4}`, "partial", nil},
	} {
		u, status := parseReportedOpenAIUsage([]byte(tc.raw))
		if status != tc.status {
			t.Errorf("%s: status=%s want %s", tc.raw, status, tc.status)
		}
		if tc.cache != nil && (u == nil || u.CachedInputTokens == nil || *u.CachedInputTokens != 0) {
			t.Errorf("explicit zero lost: %+v", u)
		}
		if tc.status == "invalid" && u != nil {
			t.Errorf("invalid usage retained: %+v", u)
		}
	}
}
