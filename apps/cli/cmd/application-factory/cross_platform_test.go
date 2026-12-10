package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestCrossPlatformCapabilityPlanning(t *testing.T) {
	cases := map[string][]string{
		"api-client":    {"backend"},
		"data-grid":     {"authorization", "api-client"},
		"geospatial":    {"authorization"},
		"offline-sync":  {"authorization", "api-client", "audit"},
		"media-capture": {"files", "api-client"},
		"mobile-shell":  {"identity", "api-client"},
		"desktop-shell": {"identity", "api-client"},
		"workflow":      {"authorization", "audit"},
		"import-export": {"files", "audit"},
		"feedback":      {"files", "identity"},
	}
	for id, requires := range cases {
		t.Run(id, func(t *testing.T) {
			m := strings.Replace(scaffoldManifest, `"deployment":"local"`, `"capabilities":["`+id+`"],"deployment":"local"`, 1)
			p, err := plan(strings.NewReader(m))
			if err != nil {
				t.Fatal(err)
			}
			if p.Mode != "plan-only" {
				t.Fatal(p.Mode)
			}
			seen := map[string]bool{}
			found := false
			for _, s := range p.Steps {
				if seen[s.ID] {
					t.Fatal("duplicate step", s.ID)
				}
				for _, d := range s.Requires {
					if !seen[d] {
						t.Fatal("missing predecessor", d)
					}
				}
				if s.ID == id {
					if !reflect.DeepEqual(s.Requires, requires) || s.Provider != "capability:"+id {
						t.Fatal(s)
					}
					found = true
				}
				if s.ID == "qualification" && !seen[id] {
					t.Fatal("qualification precedes requested capability")
				}
				seen[s.ID] = true
			}
			if !found {
				t.Fatal("missing capability", id)
			}
			parent := t.TempDir()
			if _, err := generate(strings.NewReader(m), parent); err == nil {
				t.Fatal("unqualified provider generated")
			}
			entries, err := os.ReadDir(parent)
			if err != nil || len(entries) != 0 {
				t.Fatal("unexpected workspace", entries, err)
			}
		})
	}
}

func TestCrossPlatformPlanDeterministic(t *testing.T) {
	makeManifest := func(c string) string {
		return strings.Replace(scaffoldManifest, `"deployment":"local"`, `"capabilities":[`+c+`],"deployment":"local"`, 1)
	}
	a, err := plan(strings.NewReader(makeManifest(`"mobile-shell","offline-sync","media-capture","desktop-shell","data-grid"`)))
	if err != nil {
		t.Fatal(err)
	}
	b, err := plan(strings.NewReader(makeManifest(`"data-grid","desktop-shell","media-capture","offline-sync","mobile-shell"`)))
	if err != nil {
		t.Fatal(err)
	}
	aj, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	bj, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if string(aj) != string(bj) {
		t.Fatal("plan differs by input order")
	}
}
