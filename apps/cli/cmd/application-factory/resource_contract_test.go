package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestResourceContractCLI(t *testing.T) {
	raw := `{"version":1,"modules":[{"id":"crm","requires":[]}],"resources":[{"id":"contact","module":"crm","tenant_scoped":true,"fields":[{"id":"name","kind":"string","required":true}]}]}`
	var out bytes.Buffer
	if err := run([]string{"validate-resource-contract"}, strings.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var p struct {
		Mode    string `json:"mode"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(out.Bytes(), &p); err != nil || p.Mode != "plan-only" || p.Version != 1 {
		t.Fatalf("invalid advisory output: %s %v", out.String(), err)
	}
	for _, bad := range []string{strings.Replace(raw, `"tenant_scoped":true`, `"tenant_scoped":false`, 1), strings.Replace(raw, `"kind":"string"`, `"kind":"secret-input"`, 1)} {
		out.Reset()
		err := run([]string{"validate-resource-contract"}, strings.NewReader(bad), &out)
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), "secret-input") {
			t.Fatalf("failed closed or leaked input: %v %q", err, out.String())
		}
	}
}
