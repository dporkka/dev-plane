package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

const valid = `{"version":1,"name":"inventory-demo","backend":"go","ui":"syntyr","database":"postgres","capabilities":["billing","organizations"],"deployment":"nulang-cloud"}`

func TestPlanDeterministicAndDependencyOrdered(t *testing.T) {
	a, err := plan(strings.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	b, err := plan(strings.NewReader(strings.Replace(valid, `"billing","organizations"`, `"organizations","billing"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	aj, _ := json.Marshal(a)
	bj, _ := json.Marshal(b)
	if !bytes.Equal(aj, bj) {
		t.Fatalf("non-deterministic plan: %s vs %s", aj, bj)
	}
	positions := map[string]int{}
	for i, s := range a.Steps {
		if _, ok := positions[s.ID]; ok {
			t.Fatalf("duplicate step %s", s.ID)
		}
		positions[s.ID] = i
		for _, d := range s.Requires {
			if p, ok := positions[d]; !ok || p >= i {
				t.Fatalf("%s has unsatisfied dependency %s", s.ID, d)
			}
		}
	}
	for _, id := range []string{"identity", "organizations", "billing", "database", "backend", "ui", "qualification", "deployment-plan"} {
		if _, ok := positions[id]; !ok {
			t.Fatalf("missing %s", id)
		}
	}
	if a.Mode != "plan-only" {
		t.Fatalf("unsafe mode: %s", a.Mode)
	}
}

func TestRejectInvalidManifests(t *testing.T) {
	for name, input := range map[string]string{
		"version":              strings.Replace(valid, `"version":1`, `"version":2`, 1),
		"path traversal":       strings.Replace(valid, "inventory-demo", "../escape", 1),
		"unknown field":        strings.Replace(valid, `"version":1`, `"version":1,"command":"rm -rf /"`, 1),
		"duplicate key":        strings.Replace(valid, `"version":1`, `"version":1,"version":1`, 1),
		"duplicate capability": strings.Replace(valid, `"billing","organizations"`, `"billing","billing"`, 1),
		"unknown capability":   strings.Replace(valid, "billing", "shell", 1),
		"unsupported backend":  strings.Replace(valid, `"go"`, `"bash"`, 1),
		"trailing JSON":        valid + " {}",
		"oversize":             valid + strings.Repeat(" ", maxManifestBytes),
		"missing database":     strings.Replace(valid, `"database":"postgres",`, "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := plan(strings.NewReader(input)); err == nil {
				t.Fatal("accepted invalid manifest")
			}
		})
	}
}

func TestCLIRejectsInvalidWithoutOutput(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"plan"}, strings.NewReader("{}"), &out); err == nil || out.Len() != 0 {
		t.Fatalf("error=%v output=%q", err, out.String())
	}
	if err := run([]string{"apply"}, strings.NewReader(valid), &out); err == nil || out.Len() != 0 {
		t.Fatal("apply must not be available")
	}
}

func TestCLIProducesJSON(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"plan"}, strings.NewReader(valid), &out); err != nil {
		t.Fatal(err)
	}
	var result Plan
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Name != "inventory-demo" {
		t.Fatal(result.Name)
	}
}
