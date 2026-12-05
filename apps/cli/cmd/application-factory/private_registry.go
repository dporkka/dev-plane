package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"

	"github.com/ai-dev-control-plane/repoprotocol/factoryspec"
)

type privateDiscovery struct {
	Mode                 string   `json:"mode"`
	RegistrySHA256       string   `json:"registry_sha256"`
	Applications         []string `json:"applications"`
	Providers            []string `json:"providers"`
	GenerationAuthorized bool     `json:"generation_authorized"`
	DeploymentAuthorized bool     `json:"deployment_authorized"`
}

// exactRegistryObject rejects unknown, absent and null keys. Duplicate keys
// are rejected by factoryspec.CheckJSON before this helper is called.
func exactRegistryObject(raw json.RawMessage, keys ...string) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || len(m) != len(keys) {
		return nil, fmt.Errorf("invalid private registry object")
	}
	for _, k := range keys {
		if len(m[k]) == 0 || bytes.Equal(bytes.TrimSpace(m[k]), []byte("null")) {
			return nil, fmt.Errorf("invalid private registry field")
		}
	}
	return m, nil
}

// Discovery is deliberately offline and advisory. A digest is an operator
// selected integrity pin, not proof of entitlement or source qualification.
func discoverPrivateRegistry(r io.Reader, pin string) (privateDiscovery, error) {
	var result privateDiscovery
	raw, err := io.ReadAll(io.LimitReader(r, maxManifestBytes+1))
	if err != nil {
		return result, err
	}
	if len(raw) > maxManifestBytes || !sourceSHA256.MatchString(pin) || digest(raw) != pin {
		return result, fmt.Errorf("private registry size or digest mismatch")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err = factoryspec.CheckJSON(d, 0); err != nil {
		return result, fmt.Errorf("invalid private registry JSON")
	}
	if _, err = d.Token(); err != io.EOF {
		return result, fmt.Errorf("trailing private registry data")
	}
	m, err := exactRegistryObject(raw, "version", "applications", "providers")
	if err != nil {
		return result, err
	}
	var version int
	if json.Unmarshal(m["version"], &version) != nil || version != 1 {
		return result, fmt.Errorf("unsupported private registry version")
	}
	var apps, providers []json.RawMessage
	if json.Unmarshal(m["applications"], &apps) != nil || json.Unmarshal(m["providers"], &providers) != nil || len(apps) > 64 || len(providers) > 16 || len(apps)+len(providers) == 0 {
		return result, fmt.Errorf("invalid private registry entries")
	}
	result = privateDiscovery{Mode: "advisory-only", RegistrySHA256: pin, Applications: []string{}, Providers: []string{}}
	seen := map[string]bool{}
	for _, raw := range apps {
		a, err := exactRegistryObject(raw, "id", "reference_sha256", "targets")
		if err != nil {
			return privateDiscovery{}, err
		}
		id := matrixString(a, "id")
		var targets []string
		if !slug.MatchString(id) || seen[id] || !sourceSHA256.MatchString(matrixString(a, "reference_sha256")) || json.Unmarshal(a["targets"], &targets) != nil || len(targets) == 0 || len(targets) > 3 {
			return privateDiscovery{}, fmt.Errorf("invalid private application entry")
		}
		ts := map[string]bool{}
		for _, target := range targets {
			if ts[target] || (target != "web" && target != "mobile" && target != "desktop") {
				return privateDiscovery{}, fmt.Errorf("invalid private application target")
			}
			ts[target] = true
		}
		seen[id] = true
		result.Applications = append(result.Applications, id)
	}
	seen = map[string]bool{}
	for _, raw := range providers {
		p, err := exactRegistryObject(raw, "id", "policy_sha256")
		if err != nil {
			return privateDiscovery{}, err
		}
		id := matrixString(p, "id")
		if seen[id] || (id != "go-saas" && id != "ferrakit") || !sourceSHA256.MatchString(matrixString(p, "policy_sha256")) {
			return privateDiscovery{}, fmt.Errorf("invalid private provider entry")
		}
		seen[id] = true
		result.Providers = append(result.Providers, id)
	}
	sort.Strings(result.Applications)
	sort.Strings(result.Providers)
	return result, nil
}
