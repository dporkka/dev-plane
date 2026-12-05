//go:build linux

package securityscan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"
	"time"
)

func TestOPAPolicyDecision(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		ok, allow bool
	}{
		{"allow", `{"result":[{"expressions":[{"value":true,"text":"data.devplane.security.allow","location":{"row":1,"col":1}}]}]}`, true, true},
		{"deny", `{"result":[{"expressions":[{"value":false,"text":"data.devplane.security.allow","location":{"row":1,"col":1}}]}]}`, true, false},
		{"undefined", `{}`, false, false},
		{"wrong query", `{"result":[{"expressions":[{"value":true,"text":"data.other","location":{"row":1,"col":1}}]}]}`, false, false},
		{"ambiguous", `{"result":[{"expressions":[{"value":true,"text":"data.devplane.security.allow"},{"value":false}]}]}`, false, false},
		{"string", `{"result":[{"expressions":[{"value":"true","text":"data.devplane.security.allow","location":{"row":1,"col":1}}]}]}`, false, false},
		{"duplicate", `{"result":[{"expressions":[{"value":true,"value":false,"text":"data.devplane.security.allow","location":{"row":1,"col":1}}]}]}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allow, e := ParseOPAPolicyDecision([]byte(tc.raw))
			if (e == nil) != tc.ok || allow != tc.allow {
				t.Fatalf("unexpected verdict %v %v", allow, e)
			}
		})
	}
}

func TestOPARealPinnedPolicy(t *testing.T) {
	exe := os.Getenv("DEVPLANE_OPA_TEST_BINARY")
	if exe == "" {
		t.Skip("requires authenticated pinned OPA fixture")
	}
	c, e := NewHostScannerCatalog([]HostScannerEntry{{Name: "opa", License: "Apache-2.0", ExecutablePath: exe, ExecutableSHA256: "5a3fe2aee94c370a5cdf59acca2101e2a48ae17d2cf911d45f0af6cdd3fe4e6a", ProvenanceSHA256: "33425e39b5b165afbad4d6bc5af85c232a7fb9129c7c7f53492a52625a54ed15", Args: opaPolicyArgs(), Timeout: 10 * time.Second}})
	if e != nil {
		t.Fatal(e)
	}
	policy := []byte("package devplane.security\nimport rego.v1\ndefault allow := false\nallow if { input.reviewed == true }\n")
	hash := func(x []byte) string { h := sha256.Sum256(x); return hex.EncodeToString(h[:]) }
	var decisions []string
	for _, tc := range []struct {
		input string
		allow bool
	}{{`{"reviewed":true}`, true}, {`{"reviewed":false}`, false}} {
		input := []byte(tc.input)
		pin := OPAPolicyPin{PolicySHA256: hash(policy), InputSHA256: hash(input)}
		r, e := c.EvaluateOPAPolicy(context.Background(), pin, policy, input)
		if e != nil || r.Allow != tc.allow || r.Execution == nil {
			t.Fatalf("unexpected real policy decision %+v %v", r, e)
		}
		if !validSHA256(r.Execution.PolicySHA256) || r.Execution.ExecutableSHA256 != "5a3fe2aee94c370a5cdf59acca2101e2a48ae17d2cf911d45f0af6cdd3fe4e6a" {
			t.Fatal("missing measured identity")
		}
		catalogDigest, err := c.PolicySHA256("opa")
		if err != nil || r.Execution.PolicySHA256 != catalogDigest {
			t.Fatal("catalog identity not preserved", err)
		}
		if r.DecisionSHA256 != hash([]byte("dev-plane/opa-policy-decision/v1\x00"+catalogDigest+pin.PolicySHA256+pin.InputSHA256)) {
			t.Fatal("incorrect composite decision identity")
		}
		decisions = append(decisions, r.DecisionSHA256)
		pin.PolicySHA256 = hash([]byte("other policy"))
		if _, e = c.EvaluateOPAPolicy(context.Background(), pin, policy, input); e == nil {
			t.Fatal("wrong policy pin admitted")
		}
	}
	if decisions[0] == decisions[1] {
		t.Fatal("measured policy omitted input identity")
	}
}

func TestOPARealBuiltinError(t *testing.T) {
	exe := os.Getenv("DEVPLANE_OPA_TEST_BINARY")
	if exe == "" {
		t.Skip("requires authenticated pinned OPA fixture")
	}
	c, e := NewHostScannerCatalog([]HostScannerEntry{{Name: "opa", License: "Apache-2.0", ExecutablePath: exe, ExecutableSHA256: "5a3fe2aee94c370a5cdf59acca2101e2a48ae17d2cf911d45f0af6cdd3fe4e6a", ProvenanceSHA256: "33425e39b5b165afbad4d6bc5af85c232a7fb9129c7c7f53492a52625a54ed15", Args: opaPolicyArgs(), Timeout: 10 * time.Second}})
	if e != nil {
		t.Fatal(e)
	}
	policy := []byte("package devplane.security\nimport rego.v1\ninvalid if { to_number(input.value) == 1 }\nallow if { not invalid }\n")
	input := []byte(`{"value":"not-a-number"}`)
	h := func(x []byte) string { v := sha256.Sum256(x); return hex.EncodeToString(v[:]) }
	r, e := c.EvaluateOPAPolicy(context.Background(), OPAPolicyPin{PolicySHA256: h(policy), InputSHA256: h(input)}, policy, input)
	if e == nil || r != nil {
		t.Fatal("evaluation error did not fail closed", r, e)
	}
}
