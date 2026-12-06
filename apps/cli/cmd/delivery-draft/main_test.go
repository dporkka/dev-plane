package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

const sample = `{"offer_id":"application-rescue","revision":"v1","scope_id":"scope-a","tenant_id":"tenant-a","revenue":{"catalog_version":"sales-v1","currency":"USD","minor_units":10000},"cost_catalog":{"version":"cost-v1","currency":"USD","rates":[{"id":"labor","minor_units":1000},{"id":"compute","minor_units":200},{"id":"hosting","minor_units":100},{"id":"support","minor_units":500},{"id":"provider-fees","minor_units":100}]},"cost_quantities":[{"id":"labor","quantity":2},{"id":"compute","quantity":3},{"id":"hosting","quantity":1},{"id":"support","quantity":1},{"id":"provider-fees","quantity":1}]}`

func TestDraftJSON(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"json"}, strings.NewReader(sample), &out); err != nil {
		t.Fatal(err)
	}
	var p struct {
		Profit int64  `json:"estimated_gross_profit_minor_units"`
		Status string `json:"status"`
		Tenant string `json:"tenant_id"`
	}
	if err := json.Unmarshal(out.Bytes(), &p); err != nil || p.Profit != 6700 || p.Status != "review-only" || p.Tenant != "tenant-a" {
		t.Fatalf("unexpected output: %s %v", out.String(), err)
	}
}

func TestDraftHTMLExcludesPrivateEconomics(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"html"}, strings.NewReader(sample), &out); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{"REVIEW ONLY", "application-rescue", "10000", "USD", "rollback-proven"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s", want)
		}
	}
	for _, bad := range []string{"tenant-a", "6700", "3300", "<script", "cost-v1"} {
		if strings.Contains(s, bad) {
			t.Fatalf("leaked %s", bad)
		}
	}
}

func TestDraftRejectsMalformedWithoutOutput(t *testing.T) {
	for _, input := range []string{
		sample + " {}", strings.Replace(sample, `"revision":"v1"`, `"revision":"v1","revision":"v2"`, 1),
		strings.Replace(sample, `"revision":"v1"`, `"revision":"v1","extra":true`, 1),
		strings.Replace(sample, `"revision":"v1"`, `"Revision":"v1"`, 1),
		strings.Replace(sample, `"minor_units":10000`, `"minor_units":null`, 1),
		strings.Replace(sample, `"quantity":2`, `"quantity":null`, 1),
		strings.Repeat(" ", maxInput+1) + sample,
	} {
		var out bytes.Buffer
		if err := run([]string{"html"}, strings.NewReader(input), &out); err == nil || out.Len() != 0 {
			t.Fatalf("invalid input accepted or partial output emitted: %.80s", input)
		}
	}
}

func TestDraftCostCategoryAndOverflowGuards(t *testing.T) {
	cases := []struct{ name, input string }{
		{"missing support", strings.Replace(sample, `{"id":"support","quantity":1},`, "", 1)},
		{"multiplication overflow", strings.Replace(sample, `"quantity":2`, `"quantity":9223372036854775807`, 1)},
		{"accumulation overflow", strings.Replace(strings.Replace(sample, `"minor_units":1000`, `"minor_units":9223372036854775807`, 1), `"quantity":2`, `"quantity":1`, 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := run([]string{"json"}, strings.NewReader(tc.input), &out); err == nil || out.Len() != 0 {
				t.Fatal("unsafe estimate accepted")
			}
		})
	}
	t.Run("explicit zero is valid", func(t *testing.T) {
		var out bytes.Buffer
		input := strings.Replace(sample, `{"id":"support","quantity":1}`, `{"id":"support","quantity":0}`, 1)
		if err := run([]string{"json"}, strings.NewReader(input), &out); err != nil {
			t.Fatal(err)
		}
		var p struct {
			Profit int64 `json:"estimated_gross_profit_minor_units"`
		}
		if err := json.Unmarshal(out.Bytes(), &p); err != nil || p.Profit != 7200 {
			t.Fatalf("unexpected profit %d: %v", p.Profit, err)
		}
	})
}
