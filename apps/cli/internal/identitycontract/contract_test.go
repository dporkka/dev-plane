package identitycontract

import (
	"encoding/json"
	"os"
	"testing"
)

func TestSharedIdentityVectors(t *testing.T) {
	raw, err := os.ReadFile("vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name  string
		Input Input
		Allow bool
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			p, ok := Resolve(c.Input)
			if ok != c.Allow {
				t.Fatalf("allow=%v want %v", ok, c.Allow)
			}
			if ok && (p.Issuer != c.Input.Identity.Issuer || p.Subject != c.Input.Identity.Subject || p.Tenant != c.Input.Policy.Tenant || p.SessionID != c.Input.Session.ID) {
				t.Fatal("incorrect principal")
			}
			if !ok && p != (Principal{}) {
				t.Fatal("denial returned principal")
			}
		})
	}
}
