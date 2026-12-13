package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

const syntheticPrivateRegistry = `{"version":1,"applications":[{"id":"sample","reference_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","targets":["web","mobile","desktop"]}],"providers":[{"id":"go-saas","policy_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}]}`

func TestPrivateRegistryDiscovery(t *testing.T) {
	var out bytes.Buffer
	raw := syntheticPrivateRegistry
	if err := run([]string{"discover-private", digest([]byte(raw))}, strings.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Mode                 string   `json:"mode"`
		RegistrySHA256       string   `json:"registry_sha256"`
		Applications         []string `json:"applications"`
		Providers            []string `json:"providers"`
		GenerationAuthorized bool     `json:"generation_authorized"`
		DeploymentAuthorized bool     `json:"deployment_authorized"`
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Mode != "advisory-only" || result.RegistrySHA256 != digest([]byte(raw)) || strings.Join(result.Applications, ",") != "sample" || strings.Join(result.Providers, ",") != "go-saas" || result.GenerationAuthorized || result.DeploymentAuthorized {
		t.Fatal(result)
	}
	if strings.Contains(out.String(), strings.Repeat("a", 64)) || strings.Contains(out.String(), strings.Repeat("b", 64)) {
		t.Fatal("private reference pins leaked")
	}
}

func TestPrivateRegistryRejectsInvalidInputs(t *testing.T) {
	raw := syntheticPrivateRegistry
	cases := []string{
		strings.Replace(raw, `"version":1`, `"version":1,"version":1`, 1),
		strings.Replace(raw, `"version":1`, `"version":1,"deployment_authorized":true`, 1),
		strings.Replace(raw, `"id":"sample"`, `"id":"../sample"`, 1),
		strings.Replace(raw, `"web","mobile","desktop"`, `"web","web"`, 1),
		strings.Replace(raw, `"web","mobile","desktop"`, `"unknown"`, 1),
		strings.Replace(raw, `"go-saas"`, `"arbitrary"`, 1),
		strings.Replace(raw, strings.Repeat("a", 64), "main", 1),
		strings.Replace(raw, `"id":"sample"`, `"ID":"sample"`, 1),
		strings.Replace(raw, `"id":"sample"`, `"id":"sample","command":"execute"`, 1),
		strings.Replace(raw, `"targets":["web","mobile","desktop"]`, `"targets":null`, 1),
		raw + "{}",
		strings.Repeat(" ", maxManifestBytes+1),
	}
	for i, candidate := range cases {
		var out bytes.Buffer
		if err := run([]string{"discover-private", digest([]byte(candidate))}, strings.NewReader(candidate), &out); err == nil || out.Len() != 0 {
			t.Fatalf("case %d accepted", i)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"discover-private", strings.Repeat("0", 64)}, strings.NewReader(raw), &out); err == nil || out.Len() != 0 {
		t.Fatal("digest mismatch accepted")
	}
}
