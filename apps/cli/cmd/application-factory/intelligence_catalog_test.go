package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestIntelligenceCapabilityPlanning(t *testing.T) {
	cases := map[string][]string{
		"data-source-registry":       {"integrations", "audit"},
		"source-governance":          {"data-source-registry", "authorization", "audit"},
		"acquisition-budget":         {"source-governance", "usage-metering"},
		"governed-acquisition":       {"source-governance", "acquisition-budget", "jobs"},
		"observation-history":        {"governed-acquisition", "data-lifecycle"},
		"entity-resolution":          {"observation-history"},
		"saved-searches":             {"application-search", "entity-resolution"},
		"change-monitoring":          {"saved-searches", "jobs", "observation-history"},
		"monitor-notifications":      {"change-monitoring", "notification-preferences"},
		"economic-intelligence":      {"observation-history", "authorization", "audit"},
		"supplier-catalog":           {"entity-resolution", "source-governance"},
		"procurement-comparison":     {"supplier-catalog", "economic-intelligence", "approvals"},
		"governed-enrichment":        {"governed-acquisition", "acquisition-budget"},
		"affiliate-directory":        {"entity-resolution", "source-governance", "referral-attribution"},
		"affiliate-reconciliation":   {"affiliate-commissions", "source-governance"},
		"market-intelligence":        {"monitor-notifications", "economic-intelligence", "dashboards"},
		"price-comparison":           {"entity-resolution", "economic-intelligence", "dashboards"},
		"competitive-intelligence":   {"change-monitoring", "reporting"},
		"infrastructure-procurement": {"procurement-comparison", "reporting"},
		"comparison-screens":         {"price-comparison", "data-grid"},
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
