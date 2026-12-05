//go:build linux

package securityscan

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// OSVPackage is a trusted expected npm package identity, not scanner output.
type OSVPackage struct {
	Name    string
	Version string
}

// OSVNPMInput is supplied by the trusted scheduler after source inventory and
// database admission. This first adapter covers one npm package-lock only.
type OSVNPMInput struct {
	SnapshotSHA256, DatabaseSHA256 string
	ExpectedPackages               []OSVPackage
}
type OSVNPMResult struct {
	Scan      *ScanResult
	Execution *IsolatedScannerResult
}

func osvNPMArgs() []string {
	return []string{"scan", "source", "--offline", "--offline-vulnerabilities", "--all-packages", "--lockfile", "/input/package-lock.json", "--format", "json"}
}
func validOSVIdentity(s string) bool {
	return s != "" && len(s) <= 512 && utf8.ValidString(s) && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\x00\r\n\t")
}
func osvInventory(expected []OSVPackage) (map[OSVPackage]bool, error) {
	if len(expected) == 0 || len(expected) > 10000 {
		return nil, errors.New("invalid expected npm inventory size")
	}
	m := make(map[OSVPackage]bool, len(expected))
	for _, p := range expected {
		if !validOSVIdentity(p.Name) || !validOSVIdentity(p.Version) || m[p] {
			return nil, errors.New("invalid or duplicate expected npm package")
		}
		m[p] = true
	}
	return m, nil
}

// RunOSVNPM executes only a fixed offline invocation under the existing
// digest-pinned host catalog. A trusted caller must independently qualify
// database origin, completeness, freshness, expected package inventory and
// resource enforcement. No production controller or default registry uses it.
func (c *HostScannerCatalog) RunOSVNPM(ctx context.Context, p OSVNPMInput, files []SnapshotFile, database []byte) (*OSVNPMResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c == nil {
		return nil, errors.New("no host scanner catalog")
	}
	e, ok := c.entries["osv-scanner"]
	if !ok || !slices.Equal(e.Args, osvNPMArgs()) {
		return nil, errors.New("OSV offline npm invocation not admitted")
	}
	ctx, cancel := context.WithTimeout(ctx, e.Timeout)
	defer cancel()
	if len(files) != 1 || files[0].Path != "package-lock.json" || len(database) == 0 || len(database) > maxSnapshotBytes || !validSHA256(p.DatabaseSHA256) {
		return nil, errors.New("invalid OSV npm inputs")
	}
	if _, err := osvInventory(p.ExpectedPackages); err != nil {
		return nil, err
	}
	expected := append([]OSVPackage(nil), p.ExpectedPackages...)
	if err := validateOSVDatabase(database); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(database)
	if hex.EncodeToString(sum[:]) != p.DatabaseSHA256 {
		return nil, errors.New("OSV database digest mismatch")
	}
	base, err := c.PolicySHA256("osv-scanner")
	if err != nil {
		return nil, err
	}
	sort.Slice(expected, func(i, j int) bool {
		if expected[i].Name != expected[j].Name {
			return expected[i].Name < expected[j].Name
		}
		return expected[i].Version < expected[j].Version
	})
	identity, err := json.Marshal(struct {
		Base, Snapshot, Database string
		Packages                 []OSVPackage
	}{base, p.SnapshotSHA256, p.DatabaseSHA256, expected})
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256(append([]byte("dev-plane/osv-npm-offline-v2\x00"), identity...))
	start := time.Now()
	result, err := runIsolatedScanner(ctx, isolatedScannerPolicy{ExecutablePath: e.ExecutablePath, ExecutableSHA256: e.ExecutableSHA256, SnapshotSHA256: p.SnapshotSHA256, Args: e.Args, Timeout: e.Timeout, Admitted: true, AllowOSVNPMFindings: true, OSVNPMDatabase: database, OSVNPMDatabaseSHA256: p.DatabaseSHA256}, files)
	if err != nil {
		return nil, err
	}
	result.PolicySHA256 = hex.EncodeToString(h[:])
	scan, err := parseOSVNPMReport(result.ExitCode, result.Report, expected)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	scan.Duration = time.Since(start)
	return &OSVNPMResult{Scan: scan, Execution: result}, nil
}

// Reject ambiguous objects at every nesting level, including case aliases
// that encoding/json would otherwise accept. Bound depth before decoding.
func validateOSVJSON(raw []byte) error {
	if len(raw) == 0 || len(raw) > maxLegacyReport || !utf8.Valid(raw) {
		return errors.New("invalid OSV report size or encoding")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var walk func(int) error
	walk = func(depth int) error {
		if depth > 64 {
			return errors.New("OSV report nesting limit")
		}
		tok, err := d.Token()
		if err != nil {
			return err
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return err
				}
				key, ok := k.(string)
				if !ok {
					return errors.New("invalid OSV object key")
				}
				key = strings.ToLower(key)
				if seen[key] {
					return errors.New("duplicate OSV object key")
				}
				seen[key] = true
				if err = walk(depth + 1); err != nil {
					return err
				}
			}
		case '[':
			for d.More() {
				if err := walk(depth + 1); err != nil {
					return err
				}
			}
		default:
			return errors.New("invalid OSV JSON delimiter")
		}
		_, err = d.Token()
		return err
	}
	if err := walk(0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing OSV report data")
	}
	return nil
}

// This bounded, narrow profile accepts only flat OSV JSON archives. Production
// database selection and freshness are separate authoritative host decisions.
func validateOSVDatabase(raw []byte) error {
	if len(raw) == 0 || len(raw) > maxSnapshotBytes {
		return errors.New("invalid OSV database size")
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return errors.New("invalid OSV database archive")
	}
	if len(z.File) == 0 || len(z.File) > 100000 {
		return errors.New("invalid OSV database record count")
	}
	var total uint64
	seen := map[string]bool{}
	for _, f := range z.File {
		if path.Base(f.Name) != f.Name || !strings.HasSuffix(f.Name, ".json") || !f.Mode().IsRegular() || seen[f.Name] || f.UncompressedSize64 == 0 || f.UncompressedSize64 > 4<<20 || f.UncompressedSize64 > (256<<20)-total {
			return errors.New("invalid OSV database member or expansion budget")
		}
		seen[f.Name] = true
		total += f.UncompressedSize64
	}
	return nil
}
func osvObject(raw []byte, allowed ...string) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, errors.New("invalid OSV object")
	}
	for k := range m {
		if !slices.Contains(allowed, k) {
			return nil, errors.New("unknown OSV report field")
		}
	}
	return m, nil
}
func osvArray(raw []byte) ([]json.RawMessage, error) {
	if !isJSONArray(raw) {
		return nil, errors.New("invalid OSV array")
	}
	var a []json.RawMessage
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, errors.New("invalid OSV array")
	}
	return a, nil
}
func osvString(raw []byte) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}
func parseOSVNPMReport(exit int, raw []byte, expected []OSVPackage) (*ScanResult, error) {
	if exit != 0 && exit != 1 {
		return nil, fmt.Errorf("OSV execution failed: exit %d", exit)
	}
	want, err := osvInventory(expected)
	if err != nil {
		return nil, err
	}
	if err = validateOSVJSON(raw); err != nil {
		return nil, err
	}
	report, err := osvObject(raw, "results", "experimental_config")
	if err != nil {
		return nil, err
	}
	if config, ok := report["experimental_config"]; ok {
		c, e := osvObject(config, "licenses")
		if e != nil {
			return nil, e
		}
		l, e := osvObject(c["licenses"], "summary", "allowlist")
		if e != nil {
			return nil, e
		}
		if string(l["summary"]) != "false" || !(string(l["allowlist"]) == "null" || string(l["allowlist"]) == "[]") {
			return nil, errors.New("unexpected OSV license mode")
		}
	}
	results, err := osvArray(report["results"])
	if err != nil || len(results) != 1 {
		return nil, errors.New("unexpected or missing OSV npm report scope")
	}
	source, err := osvObject(results[0], "source", "packages")
	if err != nil {
		return nil, err
	}
	origin, err := osvObject(source["source"], "path", "type")
	if err != nil {
		return nil, err
	}
	packages, err := osvArray(source["packages"])
	if err != nil || osvString(origin["path"]) != "/input/package-lock.json" || osvString(origin["type"]) != "lockfile" || len(packages) != len(want) {
		return nil, errors.New("OSV package coverage mismatch")
	}
	findings := []Finding{}
	for _, entry := range packages {
		pkg, err := osvObject(entry, "package", "vulnerabilities", "groups", "dependency_groups")
		if err != nil {
			return nil, err
		}
		info, err := osvObject(pkg["package"], "name", "version", "ecosystem", "purl", "deprecated")
		if err != nil {
			return nil, err
		}
		id := OSVPackage{osvString(info["name"]), osvString(info["version"])}
		if osvString(info["ecosystem"]) != "npm" || !want[id] {
			return nil, errors.New("unexpected OSV package")
		}
		if d, ok := info["deprecated"]; ok && string(d) != "false" {
			return nil, errors.New("unsupported OSV deprecated package verdict")
		}
		delete(want, id)
		v, ok := pkg["vulnerabilities"]
		if !ok {
			if g, has := pkg["groups"]; has && string(g) != "[]" {
				return nil, errors.New("OSV groups without vulnerabilities")
			}
			continue
		}
		vulns, err := osvArray(v)
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		for _, vuln := range vulns {
			var m map[string]json.RawMessage
			if err = json.Unmarshal(vuln, &m); err != nil || m == nil {
				return nil, errors.New("invalid OSV advisory")
			}
			rule := osvString(m["id"])
			if !validOSVIdentity(rule) || seen[rule] {
				return nil, errors.New("invalid or duplicate OSV finding")
			}
			seen[rule] = true
			findings = append(findings, Finding{Rule: rule, File: "package-lock.json", Severity: SeverityHigh, Confidence: ConfidenceHigh, Message: "OSV advisory matched " + id.Name + "@" + id.Version})
		}
		if len(vulns) == 0 {
			if g, has := pkg["groups"]; has && string(g) != "[]" {
				return nil, errors.New("OSV groups without vulnerabilities")
			}
		}
	}
	if len(want) != 0 || (exit == 0 && len(findings) != 0) || (exit == 1 && len(findings) == 0) {
		return nil, errors.New("OSV exit code, inventory and findings disagree")
	}
	return &ScanResult{ScannerName: "osv-scanner", Findings: findings, Summary: buildSummary(findings, 1)}, nil
}
