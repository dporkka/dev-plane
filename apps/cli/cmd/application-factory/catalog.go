package main

import (
	"sort"
)

type CapabilityDescriptor struct {
	ID        string   `json:"id"`
	Requires  []string `json:"requires"`
	Readiness string   `json:"readiness"`
}
type CatalogProvider struct {
	Step            string `json:"step"`
	ID              string `json:"provider"`
	Version         string `json:"version"`
	Readiness       string `json:"readiness"`
	ContractVersion int    `json:"contract_version"`
	SHA256          string `json:"sha256"`
	License         string `json:"license"`
	LicenseScope    string `json:"license_scope"`
	Constraint      string `json:"constraint"`
}
type CapabilityCatalog struct {
	Version      int                    `json:"version"`
	Mode         string                 `json:"mode"`
	Capabilities []CapabilityDescriptor `json:"capabilities"`
	Providers    []CatalogProvider      `json:"providers"`
}

func capabilityCatalog() CapabilityCatalog {
	c := CapabilityCatalog{Version: 1, Mode: "advisory-only", Capabilities: []CapabilityDescriptor{}, Providers: []CatalogProvider{}}
	deps := capabilityDependencies()
	keys := make([]string, 0, len(deps))
	for k := range deps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c.Capabilities = append(c.Capabilities, CapabilityDescriptor{ID: k, Requires: deps[k], Readiness: "plan-only"})
	}
	for _, p := range providerRegistry() {
		d := CatalogProvider{Step: p.Step, ID: p.ID, Version: p.Version, Readiness: p.Readiness, ContractVersion: p.ContractVersion, SHA256: providerIdentity(p), License: "unverified", LicenseScope: "no redistribution claim", Constraint: "subject to renderPlan acceptance"}
		switch {
		case p.Step == "backend" && p.ID == "typescript":
			d.Constraint = "independent Fastify candidate; integrity pins only; generation denied pending independent review"
			d.License = "MIT"
			d.LicenseScope = "original scaffold; dependency licenses require independent admission"
		case p.Step == "backend" && p.ID == "go" && p.Version == "1.0.0":
			d.Constraint = "headless scaffold"

		}
		c.Providers = append(c.Providers, d)
	}
	return c
}
