// application-factory compiles a bounded application manifest into a read-only plan.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"sort"
	"syscall"
	"time"
)

const maxManifestBytes = 64 * 1024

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
	raw, err := io.ReadAll(io.LimitReader(r, maxManifestBytes+1))
	if err != nil {
		return m, err
	}
	if len(raw) > maxManifestBytes {
		return m, fmt.Errorf("manifest exceeds %d bytes", maxManifestBytes)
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

func capabilityDependencies() map[string][]string {
	return map[string][]string{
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
		"onboarding":                {"organizations", "notifications"},
		"entitlements":              {"billing", "authorization"},
		"usage-metering":            {"entitlements", "audit"},
		"checkout":                  {"billing", "entitlements"},
		"billing-portal":            {"checkout", "identity"},
		"payment-recovery":          {"billing", "notifications", "audit"},
		"notification-preferences":  {"notifications", "identity"},
		"file-management":           {"files", "audit"},
		"resource-crud":             {"authorization", "api-client"},
		"application-search":        {"resource-crud"},
		"dashboards":                {"reporting"},
		"scheduled-reports":         {"reporting", "jobs", "notifications"},
		"jobs":                      {"backend", "database"},
		"webhooks":                  {"jobs", "audit", "authorization"},
		"integrations":              {"webhooks", "identity-service-accounts"},
		"feature-flags":             {"authorization", "audit"},
		"customer-support":          {"feedback", "notifications"},
		"data-lifecycle":            {"import-export", "audit"},
		"product-analytics":         {"audit", "authorization"},
		"approvals":                 {"workflow", "notifications"},
		"feedback":                  {"files", "identity"},
	}
}

func plan(r io.Reader) (Plan, error) {
	m, err := decodeManifest(r)
	if err != nil {
		return Plan{}, err
	}
	// Fixed, declarative dependency graph. No user-controlled commands,
	// paths, template downloads, or execution are permitted in this phase.
	deps := capabilityDependencies()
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

func run(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 7 && args[0] == "verify-environment-contents" {
		return writeEnvironmentContents(in, out, args[1:])
	}
	if len(args) == 1 && args[0] == "plan-build" {
		return writeBuildRecipePlan(in, out)
	}
	if len(args) == 3 && args[0] == "lock-environment" {
		recipe, err := openReceipt(args[1])
		if err != nil {
			return err
		}
		defer func() { _ = recipe.Close() }()
		result, err := lockEnvironment(in, recipe, args[2])
		if err != nil {
			return err
		}
		return writeEnvironmentLock(out, result)
	}
	if len(args) == 4 && args[0] == "verify-environment-lock" {
		recipe, err := openReceipt(args[1])
		if err != nil {
			return err
		}
		defer func() { _ = recipe.Close() }()
		candidate, err := openReceipt(args[3])
		if err != nil {
			return err
		}
		defer func() { _ = candidate.Close() }()
		return verifyEnvironmentLock(in, recipe, candidate, args[2])
	}

	if len(args) == 2 && args[0] == "verify-private-reference" {
		// In-process callers provide finite readers. The standalone CLI
		// uses the process-owned input watchdog in main instead.
		raw, err := io.ReadAll(io.LimitReader(in, maxManifestBytes+1))
		if err != nil {
			return err
		}
		return writePrivateReference(context.Background(), raw, args[1], githubSourceAPI{}, out)
	}

	if len(args) == 2 && args[0] == "discover-private" {
		result, err := discoverPrivateRegistry(in, args[1])
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	}

	if len(args) == 2 && args[0] == "native-tokens" {
		return writeNativeTokens(args[1], out)
	}
	if len(args) == 4 && args[0] == "plan-target" {
		matrix, err := openReceipt(args[1])
		if err != nil {
			return err
		}
		defer func() { _ = matrix.Close() }()
		result, err := planTarget(in, matrix, args[2], args[3])
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	}
	if len(args) == 1 && args[0] == "capabilities" {
		return json.NewEncoder(out).Encode(capabilityCatalog())
	}
	if len(args) == 6 && args[0] == "verified-lifecycle" {
		baseline, err := openReceipt(args[1])
		if err != nil {
			return err
		}
		defer func() { _ = baseline.Close() }()
		receipt, err := openReceipt(args[2])
		if err != nil {
			return err
		}
		defer func() { _ = receipt.Close() }()
		report, err := verifiedLifecycle(context.Background(), baseline, in, receipt, args[3], args[4], args[5])
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}
	if len(args) == 2 && args[0] == "lifecycle" {
		baseline, err := openReceipt(args[1])
		if err != nil {
			return fmt.Errorf("open baseline manifest: %w", err)
		}
		defer func() { _ = baseline.Close() }()
		result, err := lifecycle(baseline, in)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(result)
	}
	if len(args) == 5 && args[0] == "resolve-private-source" {
		policy, err := sourcePolicyFile(args[1], args[2])
		if err != nil {
			return err
		}
		key, err := loadSourceAuthority()
		if err != nil {
			return err
		}
		authorization, err := sourceGrantFile(args[3], key, policy.policySHA256)
		if err != nil {
			return err
		}
		policy.authorization = &authorization
		policy.authorityCheck = func() error { return checkSourceRevocation(authorization) }
		dir, err := resolvePrivateSource(context.Background(), policy, githubSourceAPI{}, args[4])
		if err != nil {
			return err
		}
		if err = policy.authorityCheck(); err == nil && !time.Now().Before(authorization.ExpiresAt) {
			err = context.DeadlineExceeded
		}
		if err == nil {
			_, err = fmt.Fprintln(out, dir)
		}
		if err != nil {
			if cleanupErr := os.RemoveAll(dir); cleanupErr != nil {
				return errors.Join(err, cleanupErr)
			}
			return err
		}
		return nil
	}

	if len(args) == 5 && args[0] == "handoff" {
		receipt, err := openReceipt(args[1])
		if err != nil {
			return err
		}
		defer func() { _ = receipt.Close() }()
		result, err := handoff(context.Background(), in, receipt, args[2], args[3], args[4])
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(result)
	}

	if len(args) == 2 && args[0] == "generate" {
		receipt, err := generate(in, args[1])
		if err != nil {
			return err
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(receipt); err != nil {
			if cleanupErr := os.RemoveAll(receipt.Workspace); cleanupErr != nil {
				return errors.Join(err, fmt.Errorf("remove generated workspace %s: %w", receipt.Workspace, cleanupErr))
			}
			return err
		}
		return nil
	}
	if len(args) == 1 && args[0] == "registry" {
		return json.NewEncoder(out).Encode(providerRegistry())
	}
	if len(args) != 1 || args[0] != "plan" {
		return fmt.Errorf("usage: application-factory plan | verify-environment-contents <recipe-file> <sha256> <source> <toolchain> <dependencies> <policy> | plan-build | lock-environment <recipe-file> <sha256> | verify-environment-lock <recipe-file> <sha256> <lock-file> | plan-target <matrix-file> <sha256> <target> | registry | discover-private <sha256> | verify-private-reference <sha256> | capabilities | native-tokens <json|typescript|license> | lifecycle <baseline-manifest> | verified-lifecycle <baseline-manifest> <receipt-file> <checkout> <repository-id> <candidate-sha> | generate <workspace-parent> | handoff <receipt-file> <checkout> <repository-id> <candidate-sha> | resolve-private-source <policy-file> <sha256> <signed-grant-file> <private-parent>")
	}
	p, err := plan(in)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(p)
}

func main() {
	// Convert a closed stdout pipe into a write error so run can clean up.
	signal.Ignore(syscall.SIGPIPE)
	args := os.Args[1:]
	var err error
	if len(args) == 2 && args[0] == "verify-private-reference" {
		err = runPrivateReferenceProcess(os.Stdin, os.Stdout, args[1], githubSourceAPI{}, 60*time.Second)
	} else {
		err = run(args, os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
