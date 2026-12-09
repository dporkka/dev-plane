package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const targetFixture = `{"version":"factory.compatibility.v1","qualification":"source-pinned-only","production_authorized":false,"targets":{"cloud-workspace":{"status":"candidate","deployment_authorized":false,"required_evidence":["kvm"]},"portable-wasm":{"status":"candidate","deployment_authorized":false,"required_evidence":["parity"]},"wasm-workflow":{"status":"unsupported","deployment_authorized":false,"required_evidence":["parity"]}}}`

func TestPlanTargetPinnedAdvisoryOnly(t *testing.T) {
	file := filepath.Join(t.TempDir(), "matrix.json")
	if e := os.WriteFile(file, []byte(targetFixture), 0600); e != nil {
		t.Fatal(e)
	}
	var out bytes.Buffer
	if e := run([]string{"plan-target", file, digest([]byte(targetFixture)), "cloud-workspace"}, strings.NewReader(valid), &out); e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{`"mode":"plan-only"`, `"deployment_authorized":false`, `"target":"cloud-workspace"`, digest([]byte(targetFixture))} {
		if !strings.Contains(out.String(), s) {
			t.Fatalf("missing %s in %s", s, out.String())
		}
	}
}
func TestPlanTargetRejectsUnsafeMatrixAndIncompatibleTarget(t *testing.T) {
	for _, tc := range []struct{ name, raw, pin, target, manifest string }{
		{"wrong pin", targetFixture, strings.Repeat("0", 64), "cloud-workspace", valid},
		{"enabled", strings.Replace(targetFixture, `"production_authorized":false`, `"production_authorized":true`, 1), "", "cloud-workspace", valid},
		{"duplicate", strings.Replace(targetFixture, `"production_authorized":false`, `"production_authorized":true,"production_authorized":false`, 1), "", "cloud-workspace", valid},
		{"missing flag", strings.Replace(targetFixture, `"deployment_authorized":false,`, "", 1), "", "cloud-workspace", valid},
		{"unsupported", targetFixture, "", "wasm-workflow", strings.Replace(valid, `"backend":"go"`, `"backend":"nulang"`, 1)},
		{"wrong backend", targetFixture, "", "portable-wasm", valid},
		{"unknown target", targetFixture, "", "unknown", valid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "matrix.json")
			if e := os.WriteFile(file, []byte(tc.raw), 0600); e != nil {
				t.Fatal(e)
			}
			pin := tc.pin
			if pin == "" {
				pin = digest([]byte(tc.raw))
			}
			var out bytes.Buffer
			if e := run([]string{"plan-target", file, pin, tc.target}, strings.NewReader(tc.manifest), &out); e == nil || out.Len() != 0 {
				t.Fatalf("unsafe acceptance: %v %s", e, out.String())
			}
		})
	}
}
