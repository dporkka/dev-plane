package main

import (
	"bytes"
	"strings"
	"testing"
)

const draftSpec = `{"version":"factory.spec.v1","source_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","application":{"version":1,"name":"sample","backend":"go","ui":"syntyr","database":"postgres","capabilities":["identity"],"deployment":"local"},"requirements":[{"id":"REQ-001","description":"Sign in"}],"tasks":[{"id":"T-002","title":"Sign in","requirement_id":"REQ-001","depends_on":["T-001"],"acceptance":["Valid sign in succeeds"]},{"id":"T-001","title":"Harness","depends_on":[],"acceptance":["Harness runs"]}],"spending_authorized":false,"production_authorized":false,"execution_authorized":false,"review_required":true}`

func TestPlanSpecificationDraftOnly(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"plan-spec", digest([]byte(draftSpec))}, strings.NewReader(draftSpec), &out); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{`"mode":"plan-only"`, `"execution_authorized":false`, `"review_required":true`, `"verification_status":"not-run"`, digest([]byte(draftSpec)), `"id":"identity"`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s in %s", want, s)
		}
	}
	if strings.Index(s, `"id":"T-001"`) >= strings.Index(s, `"id":"T-002"`) {
		t.Fatal("dependency order not respected")
	}
}
func TestPlanSpecificationRejectsUnsafeDrafts(t *testing.T) {
	for _, tc := range []struct{ name, raw, pin string }{
		{"wrong pin", draftSpec, strings.Repeat("0", 64)},
		{"execution", strings.Replace(draftSpec, `"execution_authorized":false`, `"execution_authorized":true`, 1), ""},
		{"missing authority", strings.Replace(draftSpec, `"production_authorized":false,`, "", 1), ""},
		{"duplicate nested key", strings.Replace(draftSpec, `"id":"T-001"`, `"id":"T-001","id":"T-001"`, 1), ""},
		{"cycle", strings.Replace(draftSpec, `"depends_on":[]`, `"depends_on":["T-002"]`, 1), ""},
		{"unknown requirement", strings.Replace(draftSpec, `"requirement_id":"REQ-001"`, `"requirement_id":"REQ-099"`, 1), ""},
		{"unknown dependency", strings.Replace(draftSpec, `"depends_on":["T-001"]`, `"depends_on":["T-099"]`, 1), ""},
		{"missing acceptance", strings.Replace(draftSpec, `"acceptance":["Harness runs"]`, `"acceptance":[]`, 1), ""},
		{"unknown key", strings.Replace(draftSpec, `"review_required":true`, `"review_required":true,"run":"anything"`, 1), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pin := tc.pin
			if pin == "" {
				pin = digest([]byte(tc.raw))
			}
			var out bytes.Buffer
			if err := run([]string{"plan-spec", pin}, strings.NewReader(tc.raw), &out); err == nil || out.Len() != 0 {
				t.Fatalf("unsafe acceptance: %v %s", err, out.String())
			}
		})
	}
}
