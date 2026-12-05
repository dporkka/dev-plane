package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildRecipePlanCLI(t *testing.T) {
	d := strings.Repeat("a", 64)
	raw := `{"version":1,"name":"demo","source_sha256":"` + d + `","toolchain_sha256":"` + d + `","dependencies_sha256":"` + d + `","policy_sha256":"` + d + `","target":"freebsd-amd64","style":"go","packages":[{"name":"app","requires":["lib"]},{"name":"lib","requires":[]}]}`
	var out bytes.Buffer
	if err := run([]string{"plan-build"}, strings.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Order      []string `json:"build_order"`
		Authorized bool     `json:"execution_authorized"`
		Digest     string   `json:"recipe_sha256"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Authorized || strings.Join(got.Order, ",") != "lib,app" || len(got.Digest) != 64 {
		t.Fatalf("%+v", got)
	}
	out.Reset()
	if err := run([]string{"plan-build"}, strings.NewReader(raw+" {}"), &out); err == nil || out.Len() != 0 {
		t.Fatal("invalid recipe produced plan")
	}
}
