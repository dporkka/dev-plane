package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestApplicationFoundationCapabilityPlanning(t *testing.T) {
	cases := map[string][]string{
		"resource-schema":         {"backend"},
		"module-composition":      {"backend"},
		"resource-generation":     {"resource-schema", "module-composition", "resource-crud"},
		"resource-introspection":  {"resource-schema"},
		"generated-admin":         {"resource-crud", "resource-schema", "authorization"},
		"operation-receipts":      {"database", "authorization", "audit"},
		"durable-import-preview":  {"import-export", "resource-schema", "authorization"},
		"durable-import-commit":   {"durable-import-preview", "operation-receipts"},
		"transactional-outbox":    {"jobs", "database", "audit"},
		"job-scheduling":          {"jobs"},
		"application-preflight":   {"backend", "database"},
		"migration-planning":      {"application-preflight", "database"},
		"contract-conformance":    {"backend"},
		"application-upgrade":     {"migration-planning", "contract-conformance"},
		"deterministic-packaging": {"contract-conformance", "application-preflight"},
		"billing-conformance":     {"entitlements", "usage-metering", "operation-receipts", "contract-conformance"},
		"server-rendered-profile": {"generated-admin", "application-preflight"},
		"rich-client-profile":     {"api-client", "resource-schema", "application-preflight"},
	}
	for id, deps := range cases {
		t.Run(id, func(t *testing.T) {
			m := strings.Replace(scaffoldManifest, `"deployment":"local"`, `"capabilities":["`+id+`"],"deployment":"local"`, 1)
			p, err := plan(strings.NewReader(m))
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, s := range p.Steps {
				if seen[s.ID] {
					t.Fatal("duplicate step", s.ID)
				}
				for _, dep := range s.Requires {
					if !seen[dep] {
						t.Fatal("missing prerequisite", dep)
					}
				}
				if s.ID == id && !reflect.DeepEqual(s.Requires, deps) {
					t.Fatal(s.Requires, deps)
				}
				seen[s.ID] = true
			}
			if !seen[id] || p.Mode != "plan-only" {
				t.Fatal("missing advisory step")
			}
			dir := t.TempDir()
			if _, err = generate(strings.NewReader(m), dir); err == nil {
				t.Fatal("unqualified capability generated")
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Fatal("unexpected output", entries, err)
			}
		})
	}
}

func TestFoundationMixedCapabilitiesStayAdvisory(t *testing.T) {
	m := strings.Replace(scaffoldManifest, `"deployment":"local"`, `"capabilities":["resource-generation","durable-import-commit","billing-conformance","resource-crud","jobs","server-rendered-profile","rich-client-profile"],"deployment":"local"`, 1)
	for _, manifest := range []string{m, strings.Replace(m, `"ui":"none"`, `"ui":"syntyr"`, 1)} {
		p, err := plan(strings.NewReader(manifest))
		if err != nil || p.Mode != "plan-only" {
			t.Fatalf("plan %v: %v", p, err)
		}
		seen := map[string]bool{}
		for _, s := range p.Steps {
			if seen[s.ID] {
				t.Fatal("duplicate step", s.ID)
			}
			for _, dep := range s.Requires {
				if !seen[dep] {
					t.Fatal("missing prerequisite", dep)
				}
			}
			seen[s.ID] = true
		}
		dir := t.TempDir()
		if _, err := generate(strings.NewReader(manifest), dir); err == nil {
			t.Fatal("unqualified mixed plan generated")
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatal("unexpected output", entries, err)
		}
	}
}
