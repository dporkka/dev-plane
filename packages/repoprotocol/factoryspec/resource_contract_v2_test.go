package factoryspec

import (
	"encoding/json"
	"strings"
	"testing"
)

const resourceV2 = `{"version":2,"modules":[{"id":"crm","requires":[]}],"resources":[{"id":"contact","module":"crm","tenant_scoped":true,"fields":[{"id":"name","kind":"string","required":true}]},{"id":"deal","module":"crm","tenant_scoped":true,"fields":[{"id":"contact_ref","kind":"uuid","required":true}]}],"relationships":[{"source_resource":"deal","source_field":"contact_ref","target_resource":"contact","on_delete":"restrict"}],"roles":["writer","reader"],"default_access":"deny","policies":[{"resource":"deal","action":"read","roles":["writer","reader"]},{"resource":"contact","action":"create","roles":["writer"]}]}`

func TestResourceContractV2(t *testing.T) {
	p, err := ValidateResourceContract(strings.NewReader(resourceV2))
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != 2 || p.Mode != "plan-only" {
		t.Fatalf("unexpected plan: %+v", p)
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"default_access":"deny"`, `"roles":["reader","writer"]`, `"source_field":"contact_ref"`, `"resource":"contact","action":"create"`} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("missing %s in %s", want, b)
		}
	}
	reversed := strings.Replace(resourceV2, `"roles":["writer","reader"]`, `"roles":["reader","writer"]`, 2)
	q, err := ValidateResourceContract(strings.NewReader(reversed))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := json.Marshal(q)
	if string(b) != string(c) {
		t.Fatal("unstable plan")
	}
}

func TestResourceContractV2RejectsInvalid(t *testing.T) {
	cases := map[string]string{
		"v1 extra fields":         strings.Replace(resourceV2, `"version":2`, `"version":1`, 1),
		"unknown target":          strings.Replace(resourceV2, `"target_resource":"contact"`, `"target_resource":"missing"`, 1),
		"wrong type":              strings.Replace(resourceV2, `"kind":"uuid"`, `"kind":"string"`, 1),
		"unknown source field":    strings.Replace(resourceV2, `"source_field":"contact_ref"`, `"source_field":"missing"`, 1),
		"cascade":                 strings.Replace(resourceV2, `"on_delete":"restrict"`, `"on_delete":"cascade"`, 1),
		"wildcard role":           strings.Replace(resourceV2, `"roles":["writer","reader"]`, `"roles":["*","reader"]`, 1),
		"unknown policy role":     strings.Replace(resourceV2, `"roles":["writer"]`, `"roles":["unknown"]`, 1),
		"allow default":           strings.Replace(resourceV2, `"default_access":"deny"`, `"default_access":"allow"`, 1),
		"missing default":         strings.Replace(resourceV2, `"default_access":"deny",`, "", 1),
		"unknown operation":       strings.Replace(resourceV2, `"action":"read"`, `"action":"execute"`, 1),
		"duplicate role":          strings.Replace(resourceV2, `"roles":["writer","reader"]`, `"roles":["writer","writer"]`, 1),
		"duplicate policy":        strings.Replace(resourceV2, `{"resource":"contact","action":"create","roles":["writer"]}`, `{"resource":"deal","action":"read","roles":["writer"]}`, 1),
		"duplicate relationship":  strings.Replace(resourceV2, `"on_delete":"restrict"}]`, `"on_delete":"restrict"},{"source_resource":"deal","source_field":"contact_ref","target_resource":"contact","on_delete":"restrict"}]`, 1),
		"extra policy key":        strings.Replace(resourceV2, `"action":"read"`, `"action":"read","predicate":"true"`, 1),
		"null roles":              strings.Replace(resourceV2, `"roles":["writer","reader"]`, `"roles":null`, 1),
		"unknown policy resource": strings.Replace(resourceV2, `"resource":"deal","action":"read"`, `"resource":"missing","action":"read"`, 1),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			p, err := ValidateResourceContract(strings.NewReader(raw))
			if err == nil || p.Mode != "" {
				t.Fatalf("accepted invalid contract: %+v", p)
			}
		})
	}
}
