package factoryspec

import (
	"strings"
	"testing"
)

const crmResourceContract = `{"version":1,"modules":[{"id":"sales","requires":["contacts"]},{"id":"contacts","requires":[]}],"resources":[{"id":"contact","module":"contacts","tenant_scoped":true,"fields":[{"id":"email","kind":"email","required":true},{"id":"name","kind":"string","required":true}]},{"id":"deal","module":"sales","tenant_scoped":true,"fields":[{"id":"value","kind":"decimal","required":false}]}]}`

func TestResourceContract(t *testing.T) {
	p, err := ValidateResourceContract(strings.NewReader(crmResourceContract))
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != "plan-only" || p.Version != 1 || len(p.Modules) != 2 || p.Modules[0].ID != "contacts" || p.Modules[1].ID != "sales" || len(p.Resources) != 2 {
		t.Fatalf("unexpected result: %+v", p)
	}
}
func TestResourceContractRejectsUnsafeInput(t *testing.T) {
	cases := map[string]string{
		"duplicate":            strings.Replace(crmResourceContract, `"version":1`, `"version":1,"version":1`, 1),
		"case":                 strings.Replace(crmResourceContract, `"version":1`, `"Version":1`, 1),
		"unknown":              strings.Replace(crmResourceContract, `"required":true`, `"required":true,"sql":"select 1"`, 1),
		"null":                 strings.Replace(crmResourceContract, `"requires":[]`, `"requires":null`, 1),
		"cycle":                strings.Replace(crmResourceContract, `"requires":[]`, `"requires":["sales"]`, 1),
		"unknown dependency":   strings.Replace(crmResourceContract, `"requires":[]`, `"requires":["unknown"]`, 1),
		"duplicate dependency": strings.Replace(crmResourceContract, `"requires":["contacts"]`, `"requires":["contacts","contacts"]`, 1),
		"duplicate module":     strings.Replace(crmResourceContract, `"id":"sales"`, `"id":"contacts"`, 1),
		"unknown module":       strings.Replace(crmResourceContract, `"module":"contacts"`, `"module":"other"`, 1),
		"unscoped":             strings.Replace(crmResourceContract, `"tenant_scoped":true`, `"tenant_scoped":false`, 1),
		"missing scope":        strings.Replace(crmResourceContract, `"tenant_scoped":true,`, "", 1),
		"reserved":             strings.Replace(crmResourceContract, `"id":"email"`, `"id":"tenant_id"`, 1),
		"duplicate field":      strings.Replace(crmResourceContract, `"id":"email"`, `"id":"name"`, 1),
		"duplicate resource":   strings.Replace(crmResourceContract, `"id":"deal"`, `"id":"contact"`, 1),
		"bad type":             strings.Replace(crmResourceContract, `"kind":"email"`, `"kind":"sql"`, 1),
		"trailing":             crmResourceContract + "{}",
		"oversize":             strings.Repeat(" ", MaxSpecBytes+1),
		"invalid UTF8":         crmResourceContract + "\xff",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			p, err := ValidateResourceContract(strings.NewReader(raw))
			if err == nil || p.Mode != "" {
				t.Fatalf("accepted unsafe contract: %+v", p)
			}
		})
	}
}
