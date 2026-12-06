package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestStackOptionsDiscovery(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"stack-options"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	var c struct {
		Mode       string
		Categories []struct {
			ID      string
			Options []struct {
				ID        string
				Readiness string
			}
		}
	}
	if err := json.Unmarshal(out.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	if c.Mode != "advisory-only" {
		t.Fatal(c.Mode)
	}
	want := map[string]string{"database": "cloudflare-d1", "auth": "nuauth", "email": "aws-ses", "storage": "seaweedfs", "hosting": "google-cloud-run", "llm": "custom-router", "backend": "vertigo", "frontend": "datastar", "styling": "syntyr", "domain": "porkbun", "dns": "cloudflare", "cache": "nulang-fabric", "workflow": "restate", "mobile": "expo", "crm": "adacavo", "forms": "tally", "analytics": "websyt", "search-console": "bing-webmaster", "ssg": "zola", "commercial": "dapo-digital-products"}
	for _, cat := range c.Categories {
		for _, opt := range cat.Options {
			if opt.ID == want[cat.ID] {
				delete(want, cat.ID)
			}
			if opt.Readiness != "unqualified" {
				t.Fatalf("unexpected readiness %s", opt.Readiness)
			}
		}
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
}
func TestStackAdviceParityAndSafety(t *testing.T) {
	j := `{"version":1,"name":"pilot","choices":{"backend":["vertigo"],"database":["neon"],"mobile":["expo","swift"]}}`
	toml := "version = 1\nname = \"pilot\"\n[choices]\nbackend = [\"vertigo\"]\ndatabase = [\"neon\"]\nmobile = [\"expo\", \"swift\"]\n"
	var a, b bytes.Buffer
	if err := run([]string{"stack-advise", "json"}, strings.NewReader(j), &a); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"stack-advise", "toml"}, strings.NewReader(toml), &b); err != nil {
		t.Fatal(err)
	}
	if a.String() != b.String() {
		t.Fatal("JSON and TOML not equivalent", a.String(), b.String())
	}
	var result struct {
		Mode                 string
		Questions            []json.RawMessage
		ActivationAuthorized bool `json:"activation_authorized"`
		Warnings             []string
	}
	if err := json.Unmarshal(a.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Mode != "advisory-only" || result.ActivationAuthorized || len(result.Questions) == 0 {
		t.Fatal(a.String())
	}
	for _, bad := range []string{
		`{"version":1,"name":"pilot","name":"other","choices":{}}`,
		`{"version":1,"name":"pilot","choices":{"database":["neon"],"database":["sqlite"]}}`,
		`{"version":1,"name":"pilot","choices":{"database":["unknown"]}}`,
		`{"version":1,"name":"pilot","choices":{"database":["neon","sqlite"]}}`,
		`{"version":1,"name":"pilot","choices":{"mobile":["expo","expo"]}}`,
		`{"version":1,"name":"pilot","choices":null}`,
		`{"version":1,"name":"pilot","choices":{"database":["neon"]},"token":"secret"}`,
	} {
		var out bytes.Buffer
		if err := run([]string{"stack-advise", "json"}, strings.NewReader(bad), &out); err == nil || out.Len() != 0 {
			t.Fatal("accepted invalid input", bad)
		}
	}
	for _, bad := range []string{
		"version=1\nname='pilot'\nname='other'\n[choices]\n",
		"version=1\nname='pilot'\n[choices]\ndatabase=['unknown']\n",
		"version=1\nname='pilot'\ntoken='secret'\n[choices]\n",
	} {
		var out bytes.Buffer
		if err := run([]string{"stack-advise", "toml"}, strings.NewReader(bad), &out); err == nil || out.Len() != 0 {
			t.Fatal("accepted invalid TOML", bad)
		}
	}
}
func TestStackAdviceFlagsDatabaseConstraint(t *testing.T) {
	var out bytes.Buffer
	j := `{"version":1,"name":"pilot","choices":{"backend":["vertigo"],"database":["sqlite"]}}`
	if err := run([]string{"stack-advise", "json"}, strings.NewReader(j), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Vertigo") || !strings.Contains(out.String(), "PostgreSQL") {
		t.Fatal(out.String())
	}
}

func TestStackAdviceGoalRecommendations(t *testing.T) {
	var out bytes.Buffer
	j := `{"version":1,"name":"pilot","goal":"vertical-saas","choices":{"database":["neon"]}}`
	if err := run([]string{"stack-advise", "json"}, strings.NewReader(j), &out); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Recommendations []struct {
			Category  string
			Options   []string
			Rationale string
		}
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range result.Recommendations {
		if r.Category == "database" {
			t.Fatal("overwrote explicit selection")
		}
		if r.Category == "backend" && len(r.Options) == 1 && r.Options[0] == "vertigo" && r.Rationale != "" {
			found = true
		}
	}
	if !found {
		t.Fatal(out.String())
	}
	out.Reset()
	conflict := `{"version":1,"name":"pilot","goal":"vertical-saas","choices":{"database":["sqlite"]}}`
	if err := run([]string{"stack-advise", "json"}, strings.NewReader(conflict), &out); err != nil {
		t.Fatal(err)
	}
	result.Recommendations = nil
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || len(result.Recommendations) != 0 {
		t.Fatal(out.String(), err)
	}
}
