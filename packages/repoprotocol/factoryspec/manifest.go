package factoryspec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
)

const MaxManifestBytes = 64 * 1024

type Manifest struct {
	Version      int      `json:"version"`
	Name         string   `json:"name"`
	Backend      string   `json:"backend"`
	UI           string   `json:"ui"`
	Database     string   `json:"database"`
	Capabilities []string `json:"capabilities"`
	Deployment   string   `json:"deployment"`
}

type Step struct {
	ID       string   `json:"id"`
	Provider string   `json:"provider"`
	Requires []string `json:"requires"`
}

type Plan struct {
	Version int    `json:"version"`
	Name    string `json:"name"`
	Mode    string `json:"mode"`
	Steps   []Step `json:"steps"`
}

var slug = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

func decodeManifest(r io.Reader) (Manifest, error) {
	var m Manifest
	raw, err := io.ReadAll(io.LimitReader(r, MaxManifestBytes+1))
	if err != nil {
		return m, err
	}
	if len(raw) > MaxManifestBytes {
		return m, fmt.Errorf("manifest exceeds %d bytes", MaxManifestBytes)
	}
	// Parse the top-level keys exactly: encoding/json alone accepts duplicate
	// keys and case-insensitive struct fields.
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return m, fmt.Errorf("manifest must be a JSON object")
	}
	allowed := map[string]bool{"version": true, "name": true, "backend": true, "ui": true, "database": true, "capabilities": true, "deployment": true}
	seen := map[string]bool{}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return m, err
		}
		k, ok := key.(string)
		if !ok || !allowed[k] || seen[k] {
			return m, fmt.Errorf("unknown or duplicate manifest key: %v", key)
		}
		seen[k] = true
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return m, err
		}
		if bytes.Equal(value, []byte("null")) {
			return m, fmt.Errorf("null field: %s", k)
		}
	}
	if _, err := d.Token(); err != nil {
		return m, err
	}
	if _, err := d.Token(); err != io.EOF {
		return m, fmt.Errorf("trailing or malformed JSON")
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, err
	}
	if m.Version != 1 {
		return m, fmt.Errorf("unsupported manifest version")
	}
	if !slug.MatchString(m.Name) {
		return m, fmt.Errorf("invalid application name")
	}
	switch m.Backend {
	case "go", "rust", "typescript", "nulang":
	default:
		return m, fmt.Errorf("unsupported backend")
	}
	if m.UI != "syntyr" && m.UI != "none" {
		return m, fmt.Errorf("unsupported UI")
	}
	if m.Database != "postgres" {
		return m, fmt.Errorf("unsupported database")
	}
	if m.Deployment != "nulang-cloud" && m.Deployment != "local" {
		return m, fmt.Errorf("unsupported deployment")
	}
	return m, nil
}

func CapabilityDependencies() map[string][]string {
	return map[string][]string{
		"resource-schema":         {"backend"},
		"module-composition":      {"backend"},
		"resource-generation":     {"resource-schema", "module-composition", "resource-crud"},
		"resource-introspection":  {"resource-schema"},
		"generated-admin":         {"resource-crud", "resource-schema", "authorization"},
		"operation-receipts":      {"database", "authorization", "audit"},
		"durable-import-preview":  {"import-export", "resource-schema", "authorization"},
		"durable-import-commit":   {"durable-import-preview", "operation-receipts"},
		"transactional-outbox":    {"jobs", "database", "audit"},
		"job-scheduling":          {"jobs"},
		"application-preflight":   {"backend", "database"},
		"migration-planning":      {"application-preflight", "database"},
		"contract-conformance":    {"backend"},
		"application-upgrade":     {"migration-planning", "contract-conformance"},
		"deterministic-packaging": {"contract-conformance", "application-preflight"},
		"billing-conformance":     {"entitlements", "usage-metering", "operation-receipts", "contract-conformance"},
		"server-rendered-profile": {"generated-admin", "application-preflight"},
		"rich-client-profile":     {"api-client", "resource-schema", "application-preflight"},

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

		"identity":                  {"backend", "database"},
		"identity-oidc":             {"identity"},
		"identity-embedded":         {"identity"},
		"identity-dedicated":        {"identity-oidc"},
		"identity-shared":           {"identity-oidc"},
		"identity-passkeys":         {"identity"},
		"identity-mfa":              {"identity"},
		"identity-recovery":         {"identity"},
		"identity-audit":            {"identity", "audit"},
		"identity-service-accounts": {"identity", "authorization", "audit"},
		"identity-api-keys":         {"identity-service-accounts"},
		"identity-saml":             {"identity-oidc", "identity-audit"},
		"identity-scim":             {"organizations", "identity-audit"},
		"organizations":             {"identity"},
		"authorization":             {"organizations"},
		"billing":                   {"authorization"},
		"audit":                     {"authorization"},
		"files":                     {"authorization"},
		"notifications":             {"identity"},
		"reporting":                 {"authorization"},
		"api-client":                {"backend"},
		"data-grid":                 {"authorization", "api-client"},
		"geospatial":                {"authorization"},
		"offline-sync":              {"authorization", "api-client", "audit"},
		"media-capture":             {"files", "api-client"},
		"mobile-shell":              {"identity", "api-client"},
		"desktop-shell":             {"identity", "api-client"},
		"workflow":                  {"authorization", "audit"},
		"import-export":             {"files", "audit"},
		"pricing-catalog":           {"billing", "audit"},
		"pricing-estimates":         {"pricing-catalog", "usage-metering"},
		"payment-ledger":            {"billing", "audit"},
		"refund-reconciliation":     {"payment-ledger", "payment-recovery"},
		"usage-history":             {"usage-metering", "payment-ledger"},
		"referral-attribution":      {"organizations", "audit"},
		"affiliate-commissions":     {"referral-attribution", "payment-ledger", "refund-reconciliation"},
		"partner-payouts":           {"affiliate-commissions", "approvals"},
		"developer-portal":          {"identity-api-keys", "usage-history", "api-client"},
		"reseller-management":       {"affiliate-commissions", "entitlements"},
		"white-label-branding":      {"organizations", "files"},
		"report-sharing":            {"reporting", "files", "audit"},
		"commercial-screens":        {"pricing-estimates", "billing-portal", "usage-history"},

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
		"feedback":                 {"files", "identity"},
	}
}

// validateCapabilityGraph checks the entire fixed catalog before planning.
// Only the database and backend steps exist before capability resolution.
func validateCapabilityGraph(deps map[string][]string) error {
	roots := map[string]bool{"database": true, "backend": true}
	reserved := map[string]bool{"database": true, "backend": true, "ui": true, "qualification": true, "deployment-plan": true}
	keys := make([]string, 0, len(deps))
	for id := range deps {
		keys = append(keys, id)
	}
	sort.Strings(keys)
	for _, id := range keys {
		if reserved[id] || !slug.MatchString(id) {
			return fmt.Errorf("invalid capability graph node: %s", id)
		}
	}
	state := map[string]uint8{}
	var visit func(string) error
	visit = func(id string) error {
		if roots[id] || state[id] == 2 {
			return nil
		}
		if state[id] == 1 {
			return fmt.Errorf("capability dependency cycle: %s", id)
		}
		required, ok := deps[id]
		if !ok {
			return fmt.Errorf("unknown capability dependency: %s", id)
		}
		state[id] = 1
		seen := map[string]bool{}
		for _, dep := range required {
			if seen[dep] {
				return fmt.Errorf("duplicate capability dependency: %s", dep)
			}
			seen[dep] = true
			if err := visit(dep); err != nil {
				return err
			}
		}
		state[id] = 2
		return nil
	}
	for _, id := range keys {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

func PlanManifest(r io.Reader) (Plan, error) {
	m, err := decodeManifest(r)
	if err != nil {
		return Plan{}, err
	}
	// Fixed, declarative dependency graph. No user-controlled commands,
	// paths, template downloads, or execution are permitted in this phase.
	deps := CapabilityDependencies()
	if err := validateCapabilityGraph(deps); err != nil {
		return Plan{}, err
	}
	requested := map[string]bool{}
	for _, c := range m.Capabilities {
		if _, ok := deps[c]; !ok {
			return Plan{}, fmt.Errorf("unsupported capability: %s", c)
		}
		if requested[c] {
			return Plan{}, fmt.Errorf("duplicate capability: %s", c)
		}
		requested[c] = true
	}
	modes := 0
	for _, mode := range []string{"identity-embedded", "identity-dedicated", "identity-shared"} {
		if requested[mode] {
			modes++
		}
	}
	if modes > 1 {
		return Plan{}, fmt.Errorf("identity deployment modes are mutually exclusive")
	}
	p := Plan{Version: 1, Name: m.Name, Mode: "plan-only"}
	seen := map[string]bool{}
	add := func(id, provider string, requires ...string) {
		if requires == nil {
			requires = []string{}
		}
		p.Steps = append(p.Steps, Step{ID: id, Provider: provider, Requires: requires})
		seen[id] = true
	}
	add("database", m.Database)
	add("backend", m.Backend, "database")
	var visit func(string)
	visit = func(c string) {
		if seen[c] {
			return
		}
		for _, d := range deps[c] {
			visit(d)
		}
		add(c, "capability:"+c, deps[c]...)
	}
	keys := make([]string, 0, len(requested))
	for c := range requested {
		keys = append(keys, c)
	}
	sort.Strings(keys)
	for _, c := range keys {
		visit(c)
	}
	if m.UI != "none" {
		add("ui", m.UI, "backend")
	}
	required := make([]string, 0, len(p.Steps))
	for _, s := range p.Steps {
		required = append(required, s.ID)
	}
	add("qualification", "dev-plane", required...)
	add("deployment-plan", m.Deployment, "qualification")
	return p, nil
}
