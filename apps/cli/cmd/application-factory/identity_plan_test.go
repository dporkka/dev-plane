package main

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func identityManifest(backend, caps string) string {
	return `{"version":1,"name":"identity-demo","backend":"` + backend + `","ui":"none","database":"postgres","capabilities":[` + caps + `],"deployment":"local"}`
}

func TestIdentityPlanBoundaries(t *testing.T) {
	for _, backend := range []string{"go", "rust", "typescript", "nulang"} {
		t.Run(backend, func(t *testing.T) {
			manifest := identityManifest(backend, `"identity-dedicated","identity-passkeys","identity-mfa","identity-recovery","identity-service-accounts","identity-api-keys","identity-scim","identity-saml"`)
			p, err := plan(strings.NewReader(manifest))
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]Step{}
			for _, step := range p.Steps {
				if _, ok := seen[step.ID]; ok {
					t.Fatal("duplicate step", step.ID)
				}
				for _, d := range step.Requires {
					if _, ok := seen[d]; !ok {
						t.Fatal("missing predecessor", d)
					}
				}
				seen[step.ID] = step
			}
			for id, deps := range map[string][]string{
				"identity-dedicated":        {"identity-oidc"},
				"identity-passkeys":         {"identity"},
				"identity-mfa":              {"identity"},
				"identity-recovery":         {"identity"},
				"identity-service-accounts": {"identity", "authorization", "audit"},
				"identity-api-keys":         {"identity-service-accounts"},
				"identity-scim":             {"organizations", "identity-audit"},
				"identity-saml":             {"identity-oidc", "identity-audit"},
				"identity-audit":            {"identity", "audit"},
			} {
				s, ok := seen[id]
				if !ok || s.Provider != "capability:"+id || !reflect.DeepEqual(s.Requires, deps) {
					t.Fatal(id, s)
				}
				if !slices.Contains(seen["qualification"].Requires, id) {
					t.Fatal("missing qualification gate", id)
				}
			}
			parent := t.TempDir()
			if _, err := generate(strings.NewReader(manifest), parent); err == nil {
				t.Fatal("unqualified identity generation accepted")
			}
			files, err := os.ReadDir(parent)
			if err != nil || len(files) != 0 {
				t.Fatal("generation wrote files", files, err)
			}
		})
	}
}

func TestIdentityModesMutuallyExclusive(t *testing.T) {
	for _, caps := range []string{
		`"identity-dedicated","identity-shared"`,
		`"identity-embedded","identity-dedicated"`,
		`"identity-embedded","identity-shared"`,
	} {
		if _, err := plan(strings.NewReader(identityManifest("go", caps))); err == nil || !strings.Contains(err.Error(), "identity deployment modes") {
			t.Fatal(caps, err)
		}
	}
}

func TestIdentityLifecycleRequalification(t *testing.T) {
	before := identityManifest("go", `"identity-embedded"`)
	after := identityManifest("go", `"identity-dedicated","identity-passkeys"`)
	r, err := lifecycle(strings.NewReader(before), strings.NewReader(after))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(r.Removed, "identity-embedded") || !slices.Contains(r.Added, "identity-dedicated") || !slices.Contains(r.Requalify, "qualification") || !slices.Contains(r.Requalify, "deployment-plan") {
		t.Fatal(r)
	}
}
