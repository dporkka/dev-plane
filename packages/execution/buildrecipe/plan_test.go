package buildrecipe

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type failingPlanWriter struct{}

func (failingPlanWriter) Write([]byte) (int, error) { return 0, errors.New("output unavailable") }

func TestCanonicalBuildPlanWriter(t *testing.T) {
	r := sample()
	r.Packages[1].Requires = []string{}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var a, b bytes.Buffer
	if err := WritePlan(bytes.NewReader(raw), &a); err != nil {
		t.Fatal(err)
	}
	if err := WritePlan(bytes.NewReader(raw), &b); err != nil {
		t.Fatal(err)
	}
	if a.String() != b.String() {
		t.Fatal("plan not deterministic")
	}
	var got struct {
		Digest     string   `json:"recipe_sha256"`
		Order      []string `json:"build_order"`
		Target     string   `json:"target"`
		Authorized bool     `json:"execution_authorized"`
	}
	if err := json.Unmarshal(a.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	id, _ := r.Digest()
	if got.Digest != id || got.Target != r.Target || got.Authorized || strings.Join(got.Order, ",") != "lib,app" {
		t.Fatalf("invalid advisory plan: %+v", got)
	}
	a.Reset()
	if err := WritePlan(strings.NewReader(string(raw)+" {}"), &a); err == nil || a.Len() != 0 {
		t.Fatal("invalid recipe emitted output")
	}
	if err := WritePlan(bytes.NewReader(raw), failingPlanWriter{}); err == nil {
		t.Fatal("writer failure hidden")
	}
}
