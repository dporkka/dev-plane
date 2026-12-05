//go:build linux

package securityscan

import (
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"sort"
	"strings"
)

// deriveFlatNPMInventory is deliberately a limited lockfile v3 profile, not
// a general npm resolver. Reject nested installs, aliases, local packages and
// workspaces rather than silently undercounting them. It inventories the
// pinned lockfile bytes, not the installed filesystem or a build artifact.
// All listed package entries are in scope, including unreachable entries;
// absent resolved URLs do not authenticate registry artifacts.
func deriveFlatNPMInventory(raw []byte) ([]OSVPackage, error) {
	if err := validateOSVJSON(raw); err != nil {
		return nil, err
	}
	var lock map[string]json.RawMessage
	if json.Unmarshal(raw, &lock) != nil || string(lock["lockfileVersion"]) != "3" {
		return nil, errors.New("unsupported npm lockfile version")
	}
	if _, ok := lock["dependencies"]; ok {
		return nil, errors.New("legacy npm dependency graph unsupported")
	}
	var packages map[string]json.RawMessage
	if json.Unmarshal(lock["packages"], &packages) != nil || len(packages) < 2 || len(packages) > 10001 {
		return nil, errors.New("invalid npm lockfile inventory")
	}
	root, ok := packages[""]
	if !ok {
		return nil, errors.New("missing npm root package")
	}
	var rootFields map[string]json.RawMessage
	if json.Unmarshal(root, &rootFields) != nil || rootFields == nil {
		return nil, errors.New("invalid npm root package")
	}
	if _, ok = rootFields["workspaces"]; ok {
		return nil, errors.New("npm workspaces unsupported")
	}
	result := make([]OSVPackage, 0, len(packages)-1)
	names := map[string]string{}
	entries := []map[string]json.RawMessage{rootFields}
	for loc, raw := range packages {
		if loc == "" {
			continue
		}
		name, ok := strings.CutPrefix(loc, "node_modules/")
		if !ok || !npmNamePattern.MatchString(name) {
			return nil, errors.New("unsupported npm install path")
		}
		var entry map[string]json.RawMessage
		if json.Unmarshal(raw, &entry) != nil || entry == nil {
			return nil, errors.New("invalid npm lockfile package")
		}
		for _, k := range []string{"link", "inBundle", "workspaces"} {
			if _, ok := entry[k]; ok {
				return nil, errors.New("unsupported npm package metadata")
			}
		}
		if v, ok := entry["name"]; ok && osvString(v) != name {
			return nil, errors.New("npm aliases unsupported")
		}
		version := osvString(entry["version"])
		if v, ok := entry["resolved"]; ok {
			u, e := url.Parse(osvString(v))
			if e != nil || u.Scheme != "https" || u.Host != "registry.npmjs.org" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery || u.Path != "/"+name+"/-/"+path.Base(name)+"-"+version+".tgz" || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") || strings.Contains(strings.ToLower(u.EscapedPath()), "%5c") {
				return nil, errors.New("unsupported npm package origin")
			}
		}
		if !validNPMVersion(version) {
			return nil, errors.New("unsupported npm version")
		}
		result = append(result, OSVPackage{Name: name, Version: version})
		names[name] = version
		entries = append(entries, entry)
	}
	// Ensure dependency edges are represented by the flat lockfile. Optional
	// omitted dependencies and non-flat resolution intentionally fail closed.
	for _, entry := range entries {
		for _, key := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
			if raw, ok := entry[key]; ok {
				var deps map[string]string
				if json.Unmarshal(raw, &deps) != nil || deps == nil {
					return nil, errors.New("invalid npm dependency graph")
				}
				for name, spec := range deps {
					if !validNPMVersion(spec) || names[name] != spec {
						return nil, errors.New("unsupported or inconsistent exact npm dependency edge")
					}
				}
			}
		}
	}
	if _, err := osvInventory(result); err != nil {
		return nil, err
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}
