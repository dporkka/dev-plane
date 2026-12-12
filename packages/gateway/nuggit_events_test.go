package gateway

import (
	"crypto/sha1"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const fixtureRepo = "acme/app"
const fixtureSecret = "test-only-nuggit-secret"
const fixtureEvent = `{"action":"update","ref_type":"branch","ref_name":"refs/heads/main","old":"1111111111111111111111111111111111111111","new":"2222222222222222222222222222222222222222","pusher":"agent@example.test","correlation_id":"req-1","repo":"acme/app","_walgit":{"schema_version":1,"seq":"42","entry_kind":"push","request_id":"req-1"}}`

func signedNuggitRequest(body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/nuggit/events", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Walgit-Delivery", fmt.Sprintf("%x", sha1.Sum([]byte(body))))
	r.Header.Set("X-Walgit-Signature", ComputeGitHubWebhookSignature([]byte(body), fixtureSecret))
	return r
}

func TestNuggitBatchContract(t *testing.T) {
	second := strings.Replace(fixtureEvent, "refs/heads/main", "refs/heads/feature", 1)
	events, err := ParseNuggitRefBatch(signedNuggitRequest("["+fixtureEvent+","+second+"]"), fixtureSecret, fixtureRepo)
	if err != nil || len(events) != 2 {
		t.Fatalf("batch: %v %v", events, err)
	}
	if events[0].Sequence != 42 || events[0].Repository != fixtureRepo || events[0].Ref != "refs/heads/main" || events[0].NewOID != strings.Repeat("2", 40) {
		t.Fatalf("unexpected normalized event: %+v", events[0])
	}
	if events[0].Key() == events[1].Key() {
		t.Fatal("different refs in same WAL entry collide")
	}
	replay, err := ParseNuggitRefBatch(signedNuggitRequest("["+fixtureEvent+"]"), fixtureSecret, fixtureRepo)
	if err != nil || len(replay) != 1 || replay[0].Key() != events[0].Key() {
		t.Fatal("event identity changed across batches")
	}
}

func TestNuggitBatchRejectsInvalid(t *testing.T) {
	cases := []struct {
		name, body, secret, repo string
		alter                    func(*http.Request)
	}{
		{"no secret", "[" + fixtureEvent + "]", "", fixtureRepo, nil},
		{"wrong secret", "[" + fixtureEvent + "]", "wrong", fixtureRepo, nil},
		{"missing signature", "[" + fixtureEvent + "]", fixtureSecret, fixtureRepo, func(r *http.Request) { r.Header.Del("X-Walgit-Signature") }},
		{"bad delivery", "[" + fixtureEvent + "]", fixtureSecret, fixtureRepo, func(r *http.Request) { r.Header.Set("X-Walgit-Delivery", "wrong") }},
		{"wrong method", "[" + fixtureEvent + "]", fixtureSecret, fixtureRepo, func(r *http.Request) { r.Method = "GET" }},
		{"wrong repo", "[" + fixtureEvent + "]", fixtureSecret, "acme/other", nil},
		{"empty scope", "[" + fixtureEvent + "]", fixtureSecret, "", nil},
		{"mixed repo", "[" + fixtureEvent + "," + strings.Replace(fixtureEvent, "acme/app", "acme/other", 1) + "]", fixtureSecret, fixtureRepo, nil},
		{"unknown schema", "[" + strings.Replace(fixtureEvent, `"schema_version":1`, `"schema_version":2`, 1) + "]", fixtureSecret, fixtureRepo, nil},
		{"invalid sequence", "[" + strings.Replace(fixtureEvent, `"42"`, `"042"`, 1) + "]", fixtureSecret, fixtureRepo, nil},
		{"bad oid", "[" + strings.Replace(fixtureEvent, strings.Repeat("2", 40), "bad", 1) + "]", fixtureSecret, fixtureRepo, nil},
		{"wrong action", "[" + strings.Replace(fixtureEvent, `"update"`, `"create"`, 1) + "]", fixtureSecret, fixtureRepo, nil},
		{"wrong ref type", "[" + strings.Replace(fixtureEvent, `"branch"`, `"tag"`, 1) + "]", fixtureSecret, fixtureRepo, nil},
		{"duplicate event", "[" + fixtureEvent + "," + fixtureEvent + "]", fixtureSecret, fixtureRepo, nil},
		{"descending sequence", "[" + fixtureEvent + "," + strings.Replace(strings.Replace(fixtureEvent, `"42"`, `"41"`, 1), "refs/heads/main", "refs/heads/feature", 1) + "]", fixtureSecret, fixtureRepo, nil},
		{"trailing JSON", "[" + fixtureEvent + "] {}", fixtureSecret, fixtureRepo, nil},
		{"null", "null", fixtureSecret, fixtureRepo, nil},
		{"empty", "[]", fixtureSecret, fixtureRepo, nil},
		{"oversize", strings.Repeat(" ", 10*1024*1024+1), fixtureSecret, fixtureRepo, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := signedNuggitRequest(c.body)
			if c.alter != nil {
				c.alter(r)
			}
			events, err := ParseNuggitRefBatch(r, c.secret, c.repo)
			if err == nil || len(events) != 0 {
				t.Fatalf("accepted or partly returned invalid batch: count=%d err=%v", len(events), err)
			}
		})
	}
}

func TestNuggitBatchSHA256CreateAndSequenceGap(t *testing.T) {
	event := strings.Replace(fixtureEvent, `"update"`, `"create"`, 1)
	event = strings.Replace(event, strings.Repeat("1", 40), strings.Repeat("0", 64), 1)
	event = strings.Replace(event, strings.Repeat("2", 40), strings.Repeat("a", 64), 1)
	event = strings.Replace(event, `"42"`, `"18446744073709551615"`, 1)
	first := strings.Replace(strings.Replace(event, `"18446744073709551615"`, `"1"`, 1), "refs/heads/main", "refs/heads/first", 1)
	events, err := ParseNuggitRefBatch(signedNuggitRequest("["+first+","+event+"]"), fixtureSecret, fixtureRepo)
	if err != nil || len(events) != 2 || events[1].Sequence != ^uint64(0) {
		t.Fatalf("valid SHA256/uint64 gap: %v %v", events, err)
	}
}
