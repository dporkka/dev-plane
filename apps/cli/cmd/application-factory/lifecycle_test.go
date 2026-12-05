package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const lifecycleBase = `{"version":1,"name":"inventory-demo","backend":"go","ui":"none","database":"postgres","capabilities":[],"deployment":"local"}`

func TestLifecycleCLI(t *testing.T) {
	file := filepath.Join(t.TempDir(), "baseline.json")
	if err := os.WriteFile(file, []byte(lifecycleBase), 0600); err != nil {
		t.Fatal(err)
	}
	desired := strings.Replace(lifecycleBase, `"capabilities":[]`, `"capabilities":["billing"]`, 1)
	var out bytes.Buffer
	if err := run([]string{"lifecycle", file}, strings.NewReader(desired), &out); err != nil {
		t.Fatal(err)
	}
	var report LifecycleReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Mode != "advisory-only" || report.BaselinePlanSHA256 == report.DesiredPlanSHA256 {
		t.Fatalf("unsafe or missing binding: %+v", report)
	}
	if !reflect.DeepEqual(report.Added, []string{"identity", "organizations", "authorization", "billing"}) {
		t.Fatalf("added: %v", report.Added)
	}
	if !reflect.DeepEqual(report.Requalify, []string{"identity", "organizations", "authorization", "billing", "qualification", "deployment-plan"}) {
		t.Fatalf("requalify: %v", report.Requalify)
	}
	if len(report.Removed) != 0 {
		t.Fatal(report.Removed)
	}
}

func TestLifecycleNoopAndRemoval(t *testing.T) {
	desired := strings.Replace(lifecycleBase, `"capabilities":[]`, `"capabilities":["billing","audit"]`, 1)
	reordered := strings.Replace(desired, `"billing","audit"`, `"audit","billing"`, 1)
	same, err := lifecycle(strings.NewReader(desired), strings.NewReader(reordered))
	if err != nil || same.BaselinePlanSHA256 != same.DesiredPlanSHA256 || len(same.Requalify) != 0 {
		t.Fatalf("noop: %+v %v", same, err)
	}
	removed, err := lifecycle(strings.NewReader(desired), strings.NewReader(lifecycleBase))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(removed.Removed, []string{"billing", "audit", "authorization", "organizations", "identity"}) {
		t.Fatalf("removal order: %v", removed.Removed)
	}
	if !reflect.DeepEqual(removed.Requalify, []string{"qualification", "deployment-plan"}) {
		t.Fatal(removed.Requalify)
	}
}

func TestLifecycleProviderImpactAndInvalid(t *testing.T) {
	desired := strings.Replace(lifecycleBase, `"go"`, `"rust"`, 1)
	r, err := lifecycle(strings.NewReader(lifecycleBase), strings.NewReader(desired))
	if err != nil || !reflect.DeepEqual(r.Changed, []string{"backend"}) || !reflect.DeepEqual(r.Requalify, []string{"backend", "qualification", "deployment-plan"}) {
		t.Fatalf("%+v %v", r, err)
	}
	for _, invalid := range []string{"{}", strings.Replace(lifecycleBase, "inventory-demo", "other", 1), lifecycleBase + " {}"} {
		if _, err := lifecycle(strings.NewReader(lifecycleBase), strings.NewReader(invalid)); err == nil {
			t.Fatalf("accepted %s", invalid)
		}
	}
}

func TestLifecycleCLIRejectsUntrustedInputs(t *testing.T) {
	dir := t.TempDir()
	baseline := filepath.Join(dir, "baseline.json")
	if err := os.WriteFile(baseline, []byte(lifecycleBase), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, path, input string }{
		{"missing", filepath.Join(dir, "missing"), lifecycleBase},
		{"directory", dir, lifecycleBase},
		{"invalid desired", baseline, "{}"},
		{"oversize desired", baseline, lifecycleBase + strings.Repeat(" ", maxManifestBytes)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := run([]string{"lifecycle", tc.path}, strings.NewReader(tc.input), &out); err == nil || out.Len() != 0 {
				t.Fatalf("error=%v output=%q", err, out.String())
			}
		})
	}
}

func TestLifecycleTransitiveProviderImpact(t *testing.T) {
	baseline := strings.Replace(lifecycleBase, `"capabilities":[]`, `"capabilities":["billing","notifications"]`, 1)
	desired := strings.Replace(baseline, `"go"`, `"rust"`, 1)
	r, err := lifecycle(strings.NewReader(baseline), strings.NewReader(desired))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"backend", "identity", "organizations", "authorization", "billing", "notifications", "qualification", "deployment-plan"}
	if !reflect.DeepEqual(r.Requalify, want) {
		t.Fatalf("got %v want %v", r.Requalify, want)
	}
	if !reflect.DeepEqual(r.Changed, []string{"backend"}) {
		t.Fatal(r.Changed)
	}
}
