package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCapabilityCatalogMatchesPlanner(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"capabilities"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	var c CapabilityCatalog
	if err := json.Unmarshal(out.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	if c.Version != 1 || c.Mode != "advisory-only" {
		t.Fatalf("%+v", c)
	}
	seen := map[string]bool{}
	for _, d := range c.Capabilities {
		if seen[d.ID] || d.Readiness != "plan-only" {
			t.Fatalf("%+v", d)
		}
		seen[d.ID] = true
		manifest := strings.Replace(scaffoldManifest, `"deployment":"local"`, `"capabilities":["`+d.ID+`"],"deployment":"local"`, 1)
		p, err := plan(strings.NewReader(manifest))
		if err != nil {
			t.Fatal(err)
		}
		matches := 0
		for _, s := range p.Steps {
			if s.ID != d.ID {
				continue
			}
			matches++
			if strings.Join(s.Requires, ",") != strings.Join(d.Requires, ",") {
				t.Fatal(s, d)
			}
		}
		if matches != 1 {
			t.Fatalf("capability %s: expected exactly one planner step, got %d", d.ID, matches)
		}
	}
	if len(seen) != 101 {
		t.Fatal(seen)
	}
	ids := map[string]bool{}
	for _, p := range c.Providers {
		if len(p.SHA256) != 64 || ids[p.SHA256] || p.License == "" || p.Readiness == "" {
			t.Fatalf("%+v", p)
		}
		ids[p.SHA256] = true

	}
	if len(ids) != len(providerRegistry()) {
		t.Fatal(ids)
	}
	var again bytes.Buffer
	if err := run([]string{"capabilities"}, strings.NewReader(""), &again); err != nil || out.String() != again.String() {
		t.Fatal("nondeterministic catalog", err)
	}
}
