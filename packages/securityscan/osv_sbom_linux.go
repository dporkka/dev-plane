//go:build linux

package securityscan

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"golang.org/x/mod/module"
	"net/url"
	"regexp"
	"strings"
)

// OSVSBOMPackage is an independent exact package identity. Ecosystem names
// follow OSV output, not Package URL type names.
type OSVSBOMPackage struct{ Ecosystem, Name, Version string }

func (p OSVSBOMPackage) purl() string {
	typ := map[string]string{"npm": "npm", "PyPI": "pypi", "Go": "golang"}[p.Ecosystem]
	return "pkg:" + typ + "/" + p.Name + "@" + p.Version
}

// Match structure before decoding individual path components. Encoded
// structural separators must never become delimiters.
func (p OSVSBOMPackage) matchesPURL(value string) bool {
	if strings.ContainsAny(value, "?#") {
		return false
	}
	at := strings.LastIndexByte(value, '@')
	if at <= 0 {
		return false
	}
	version, err := url.PathUnescape(value[at+1:])
	if err != nil || version != p.Version || strings.ContainsAny(version, "/@?#") {
		return false
	}
	return p.matchesPURLName(value[:at])
}

func (p OSVSBOMPackage) matchesPURLName(value string) bool {
	typ := map[string]string{"npm": "npm", "PyPI": "pypi", "Go": "golang"}[p.Ecosystem]
	name, ok := strings.CutPrefix(value, "pkg:"+typ+"/")
	if !ok || typ == "" || strings.ContainsAny(name, "?#") {
		return false
	}
	parts, want := strings.Split(name, "/"), strings.Split(p.Name, "/")
	if len(parts) != len(want) {
		return false
	}
	for i, part := range parts {
		decoded, e := url.PathUnescape(part)
		if e != nil || decoded != want[i] || strings.ContainsAny(decoded, "/\\?#") {
			return false
		}
	}
	return true
}

func (p OSVSBOMPackage) equivalenceKey() OSVSBOMPackage {
	if p.Ecosystem == "PyPI" {
		parts := strings.Split(p.Version, ".")
		for len(parts) > 1 && parts[len(parts)-1] == "0" {
			parts = parts[:len(parts)-1]
		}
		p.Version = strings.Join(parts, ".")
	}
	return p
}

var pypiSBOMName = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
var pypiSBOMVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){1,3}$`)

func validOSVSBOMPackage(p OSVSBOMPackage) bool {
	if !validOSVIdentity(p.Name) || !validOSVIdentity(p.Version) {
		return false
	}
	switch p.Ecosystem {
	case "npm":
		return npmNamePattern.MatchString(p.Name) && validNPMVersion(p.Version)
	case "PyPI":
		return pypiSBOMName.MatchString(p.Name) && pypiSBOMVersion.MatchString(p.Version)
	case "Go":
		return module.CheckPath(p.Name) == nil && validNPMVersion(p.Version) && module.Check(p.Name, "v"+p.Version) == nil
	default:
		return false
	}
}

// ValidateOSVSBOMVerdict qualifies a deliberately narrow flat CycloneDX 1.5
// inventory and one corresponding report. The caller supplies a separately
// established inventory and exact SBOM digest, not values derived from the
// scanner report. It is a candidate validation contract, not a scanner runner
// or an admission mechanism. Trust, provenance, artifact inventory, database
// completeness, execution identity and publication must be enforced outside.
// Unsupported components, dependency graphs, PURL qualifiers, alternate
// version spellings and unrecognized fields fail closed. The fixed staged
// filename fixture.cdx.json is part of this narrow report-scope contract.
func ValidateOSVSBOMVerdict(exit int, sbom []byte, sbomSHA256 string, expected []OSVSBOMPackage, report []byte) (*ScanResult, error) {
	if len(sbom) == 0 || len(sbom) > maxLegacyReport || !validSHA256(sbomSHA256) || len(expected) == 0 || len(expected) > 10000 {
		return nil, errors.New("invalid SBOM inventory bounds")
	}
	if h := sha256.Sum256(sbom); hex.EncodeToString(h[:]) != sbomSHA256 {
		return nil, errors.New("SBOM digest mismatch")
	}
	if err := validateOSVJSON(sbom); err != nil {
		return nil, err
	}
	root, err := osvObject(sbom, "bomFormat", "specVersion", "version", "components")
	if err != nil {
		return nil, err
	}
	if osvString(root["bomFormat"]) != "CycloneDX" || osvString(root["specVersion"]) != "1.5" || string(root["version"]) != "1" {
		return nil, errors.New("unsupported SBOM format")
	}
	components, err := osvArray(root["components"])
	if err != nil || len(components) != len(expected) {
		return nil, errors.New("SBOM inventory coverage mismatch")
	}
	want := make(map[OSVSBOMPackage]bool, len(expected))
	equivalents := make(map[OSVSBOMPackage]bool, len(expected))
	for _, p := range expected {
		if !validOSVSBOMPackage(p) || equivalents[p.equivalenceKey()] {
			return nil, errors.New("invalid or duplicate independent SBOM package")
		}
		want[p] = true
		equivalents[p.equivalenceKey()] = true
	}
	seen := make(map[OSVSBOMPackage]bool, len(components))
	for _, raw := range components {
		c, e := osvObject(raw, "type", "name", "version", "purl")
		if e != nil {
			return nil, e
		}
		if osvString(c["type"]) != "library" {
			return nil, errors.New("unsupported SBOM component type")
		}
		value := osvString(c["purl"])
		if strings.ContainsAny(value, "?#") {
			return nil, errors.New("unsupported SBOM PURL qualifiers")
		}
		p := OSVSBOMPackage{Name: osvString(c["name"]), Version: osvString(c["version"])}
		switch {
		case strings.HasPrefix(value, "pkg:npm/"):
			p.Ecosystem = "npm"
		case strings.HasPrefix(value, "pkg:pypi/"):
			p.Ecosystem = "PyPI"
		case strings.HasPrefix(value, "pkg:golang/"):
			p.Ecosystem = "Go"
		}
		if !want[p] || seen[p] || !p.matchesPURL(value) {
			return nil, errors.New("SBOM component identity mismatch")
		}
		seen[p] = true
	}
	return parseOSVInventoryReport(exit, report, want, "fixture.cdx.json", "sbom", true)
}
