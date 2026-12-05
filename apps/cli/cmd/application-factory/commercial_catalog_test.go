package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestCommercialSaaSCapabilityPlanning(t *testing.T) {
	cases := map[string][]string{
		"pricing-catalog":       {"billing", "audit"},
		"pricing-estimates":     {"pricing-catalog", "usage-metering"},
		"payment-ledger":        {"billing", "audit"},
		"refund-reconciliation": {"payment-ledger", "payment-recovery"},
		"usage-history":         {"usage-metering", "payment-ledger"},
		"referral-attribution":  {"organizations", "audit"},
		"affiliate-commissions": {"referral-attribution", "payment-ledger", "refund-reconciliation"},
		"partner-payouts":       {"affiliate-commissions", "approvals"},
		"developer-portal":      {"identity-api-keys", "usage-history", "api-client"},
		"reseller-management":   {"affiliate-commissions", "entitlements"},
		"white-label-branding":  {"organizations", "files"},
		"report-sharing":        {"reporting", "files", "audit"},
		"commercial-screens":    {"pricing-estimates", "billing-portal", "usage-history"},

		"onboarding":               {"organizations", "notifications"},
		"entitlements":             {"billing", "authorization"},
		"usage-metering":           {"entitlements", "audit"},
		"checkout":                 {"billing", "entitlements"},
		"billing-portal":           {"checkout", "identity"},
		"payment-recovery":         {"billing", "notifications", "audit"},
		"notification-preferences": {"notifications", "identity"},
		"file-management":          {"files", "audit"},
		"resource-crud":            {"authorization", "api-client"},
		"application-search":       {"resource-crud"},
		"dashboards":               {"reporting"},
		"scheduled-reports":        {"reporting", "jobs", "notifications"},
		"jobs":                     {"backend", "database"},
		"webhooks":                 {"jobs", "audit", "authorization"},
		"integrations":             {"webhooks", "identity-service-accounts"},
		"feature-flags":            {"authorization", "audit"},
		"customer-support":         {"feedback", "notifications"},
		"data-lifecycle":           {"import-export", "audit"},
		"product-analytics":        {"audit", "authorization"},
		"approvals":                {"workflow", "notifications"},
	}
	for id, deps := range cases {
		t.Run(id, func(t *testing.T) {
			m := strings.Replace(scaffoldManifest, `"deployment":"local"`, `"capabilities":["`+id+`"],"deployment":"local"`, 1)
			p, err := plan(strings.NewReader(m))
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, s := range p.Steps {
				if seen[s.ID] {
					t.Fatal("duplicate step", s.ID)
				}
				for _, dep := range s.Requires {
					if !seen[dep] {
						t.Fatal("missing prerequisite", dep)
					}
				}
				if s.ID == id && !reflect.DeepEqual(s.Requires, deps) {
					t.Fatal(s.Requires, deps)
				}
				seen[s.ID] = true
			}
			if !seen[id] || p.Mode != "plan-only" {
				t.Fatal("missing advisory step")
			}
			dir := t.TempDir()
			if _, err = generate(strings.NewReader(m), dir); err == nil {
				t.Fatal("unqualified capability generated")
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Fatal("unexpected output", entries, err)
			}
		})
	}
}
