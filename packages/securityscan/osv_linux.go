//go:build linux

package securityscan

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/mod/semver"
	"hash/crc32"
	"io"
	"math/big"
	"net/url"
	"path"
	"regexp"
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
	return s != "" && len(s) <= 512 && utf8.ValidString(s) && !strings.ContainsRune(s, utf8.RuneError) && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\x00\r\n\t")
}

var npmNamePattern = regexp.MustCompile(`^(?:@[a-z0-9._-]+/)?[a-z0-9._-]+$`)
var npmVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

var osvSeverityPattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)

func validOSVSeverity(v string) bool {
	if len(v) > 64 || !osvSeverityPattern.MatchString(v) {
		return false
	}
	r, ok := new(big.Rat).SetString(v)
	return ok && r.Sign() >= 0 && r.Cmp(big.NewRat(10, 1)) <= 0
}
func validNPMVersion(v string) bool { return npmVersionPattern.MatchString(v) && semver.IsValid("v"+v) }
func compareNPMVersion(a, b string) int {
	if a == "0" {
		if b == "0" {
			return 0
		}
		return -1
	}
	if b == "0" {
		return 1
	}
	return semver.Compare("v"+a, "v"+b)
}

func osvInventory(expected []OSVPackage) (map[OSVPackage]bool, error) {
	if len(expected) == 0 || len(expected) > 10000 {
		return nil, errors.New("invalid expected npm inventory size")
	}
	m := make(map[OSVPackage]bool, len(expected))
	for _, p := range expected {
		if !validOSVIdentity(p.Name) || !validOSVIdentity(p.Version) || !npmNamePattern.MatchString(p.Name) || !validNPMVersion(p.Version) || m[p] {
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
	return c.runOSVNPM(ctx, p, files, database, nil, DatabaseExecutionPin{})
}

// RunPreparedOSVNPM consumes a separately authorized snapshot with an exact
// controller-selected generation and authority pin. This remains a host-only
// candidate API; aggregate resource reservations and durable rollback policy
// are the controller's responsibility.
func (c *HostScannerCatalog) RunPreparedOSVNPM(ctx context.Context, p OSVNPMInput, files []SnapshotFile, db *PreparedDatabaseSnapshot, pin DatabaseExecutionPin) (*OSVNPMResult, error) {
	if err := db.verifyExecutionPin(pin, time.Now()); err != nil {
		return nil, err
	}
	if db.manifest.SHA256 != p.DatabaseSHA256 {
		return nil, errors.New("prepared database digest pin mismatch")
	}
	ctx, cancel := context.WithDeadline(ctx, db.manifest.ExpiresAt)
	defer cancel()
	return c.runOSVNPM(ctx, p, files, nil, db, pin)
}
func (c *HostScannerCatalog) runOSVNPM(ctx context.Context, p OSVNPMInput, files []SnapshotFile, database []byte, prepared *PreparedDatabaseSnapshot, pin DatabaseExecutionPin) (*OSVNPMResult, error) {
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
	if len(files) != 1 || files[0].Path != "package-lock.json" || (prepared == nil && (len(database) == 0 || len(database) > maxSnapshotBytes)) || !validSHA256(p.DatabaseSHA256) {
		return nil, errors.New("invalid OSV npm inputs")
	}
	if _, err := osvInventory(p.ExpectedPackages); err != nil {
		return nil, err
	}
	// The scheduler pin must agree with an independent inventory of the
	// exact copied lockfile, rather than trusting scanner output for coverage.
	if len(files[0].Data) > maxSnapshotBytes {
		return nil, errors.New("npm snapshot exceeds limit")
	}
	files = []SnapshotFile{{Path: files[0].Path, Data: append([]byte(nil), files[0].Data...)}}
	sourceDigest, err := SnapshotSHA256(files)
	if err != nil || sourceDigest != p.SnapshotSHA256 {
		return nil, errors.New("npm source digest mismatch")
	}
	expected, err := deriveFlatNPMInventory(files[0].Data)
	if err != nil {
		return nil, err
	}
	want, err := osvInventory(p.ExpectedPackages)
	if err != nil || len(expected) != len(want) {
		return nil, errors.New("scheduler inventory disagrees with lockfile")
	}
	for _, id := range expected {
		if !want[id] {
			return nil, errors.New("scheduler inventory disagrees with lockfile")
		}
	}
	if prepared == nil {
		if err := validateOSVDatabase(database); err != nil {
			return nil, err
		}
		sum := sha256.Sum256(database)
		if hex.EncodeToString(sum[:]) != p.DatabaseSHA256 {
			return nil, errors.New("OSV database digest mismatch")
		}
	} else if err := prepared.verifyExecutionPin(pin, time.Now()); err != nil {
		return nil, err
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
	if prepared != nil {
		h = sha256.Sum256(append([]byte("dev-plane/osv-prepared-policy/v1\x00"+pin.ManifestSHA256), h[:]...))
	}
	start := time.Now()
	result, err := runIsolatedScanner(ctx, isolatedScannerPolicy{ExecutablePath: e.ExecutablePath, ExecutableSHA256: e.ExecutableSHA256, SnapshotSHA256: p.SnapshotSHA256, Args: e.Args, Timeout: e.Timeout, Admitted: true, AllowOSVNPMFindings: true, OSVNPMDatabase: database, OSVNPMDatabaseSHA256: p.DatabaseSHA256, PreparedOSVDatabase: prepared, PreparedOSVPin: pin}, files)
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
	if prepared != nil {
		if err := prepared.verifyExecutionPin(pin, time.Now()); err != nil {
			return nil, err
		}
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
	_, _, err := validateOSVArchive(context.Background(), bytes.NewReader(raw), int64(len(raw)), 100000, 256<<20)
	return err
}

func validateOSVArchive(ctx context.Context, reader io.ReaderAt, size int64, maxRecords int, maxExpanded uint64) (int, uint64, error) {
	if err := preflightZIPDirectory(ctx, reader, size, maxRecords); err != nil {
		return 0, 0, err
	}
	z, err := zip.NewReader(reader, size)
	if err != nil {
		return 0, 0, errors.New("invalid OSV database archive")
	}
	if len(z.File) == 0 || len(z.File) > maxRecords {
		return 0, 0, errors.New("invalid OSV database record count")
	}
	var total uint64
	seen := map[string]bool{}
	for _, f := range z.File {
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
		if strings.ContainsAny(f.Name, "\\:\x00\r\n") || path.Base(f.Name) != f.Name || !strings.HasSuffix(f.Name, ".json") || !f.Mode().IsRegular() || seen[f.Name] || f.UncompressedSize64 == 0 || f.UncompressedSize64 > 4<<20 || f.UncompressedSize64 > maxExpanded-total {
			return 0, 0, errors.New("invalid OSV database member or expansion budget")
		}
		seen[f.Name] = true
		total += f.UncompressedSize64
		data, err := readVerifiedOSVMember(ctx, f)
		if err != nil {
			return 0, 0, err
		}
		if err = validateOSVJSON(data); err != nil {
			return 0, 0, errors.New("invalid OSV database JSON")
		}
		var record struct {
			ID        string          `json:"id"`
			Withdrawn json.RawMessage `json:"withdrawn"`
			Affected  []struct {
				Package struct {
					Ecosystem, Name string
					PURL            json.RawMessage `json:"purl"`
				} `json:"package"`
				Versions []string `json:"versions"`
				Ranges   []struct {
					Type   string              `json:"type"`
					Events []map[string]string `json:"events"`
				} `json:"ranges"`
			} `json:"affected"`
		}
		if json.Unmarshal(data, &record) != nil || !validOSVIdentity(record.ID) || record.ID+".json" != f.Name || len(record.Affected) == 0 || record.Withdrawn != nil {
			return 0, 0, errors.New("invalid OSV database advisory identity")
		}
		for _, a := range record.Affected {
			if a.Package.Ecosystem != "npm" || !npmNamePattern.MatchString(a.Package.Name) || (len(a.Versions) == 0 && len(a.Ranges) == 0) {
				return 0, 0, errors.New("invalid OSV database ecosystem")
			}
			if a.Package.PURL != nil {
				decoded, e := url.PathUnescape(osvString(a.Package.PURL))
				if e != nil || decoded != "pkg:npm/"+a.Package.Name {
					return 0, 0, errors.New("OSV advisory package URL identity mismatch")
				}
			}
			for _, v := range a.Versions {
				if !validNPMVersion(v) {
					return 0, 0, errors.New("unsupported OSV explicit version")
				}
			}
			if len(a.Ranges) > 1 {
				return 0, 0, errors.New("multiple OSV range objects unsupported in strict profile")
			}
			for _, r := range a.Ranges {
				if r.Type != "SEMVER" || len(r.Events) == 0 {
					return 0, 0, errors.New("unsupported OSV range")
				}
				open := false
				var previous string
				inclusive := false
				for _, event := range r.Events {
					if len(event) != 1 {
						return 0, 0, errors.New("invalid OSV range event")
					}
					for k, v := range event {
						switch k {
						case "introduced":
							if open || (v != "0" && !validNPMVersion(v)) || (previous != "" && (v == "0" || compareNPMVersion(v, previous) < 0 || (inclusive && compareNPMVersion(v, previous) == 0))) {
								return 0, 0, errors.New("invalid OSV introduction")
							}
							open = true
							previous = v
						case "fixed", "last_affected", "limit":
							if !open || !validNPMVersion(v) || compareNPMVersion(v, previous) < 0 || (k != "last_affected" && compareNPMVersion(v, previous) == 0) {
								return 0, 0, errors.New("invalid OSV range endpoint")
							}
							open = false
							previous = v
							inclusive = k == "last_affected"
						default:
							return 0, 0, errors.New("unsupported OSV range event")
						}
					}
				}
			}

		}
	}
	return len(z.File), total, nil
}

// readVerifiedOSVMember checks both decoded content and consumption of the
// entire declared compressed extent. A buffered ByteReader lets flate stop
// exactly at its stream end without hiding trailing bytes via read-ahead.
func readVerifiedOSVMember(ctx context.Context, f *zip.File) ([]byte, error) {
	if f.CompressedSize64 > 512<<20 || f.UncompressedSize64 > 4<<20 {
		return nil, errors.New("OSV member size outside profile")
	}
	raw, err := f.OpenRaw()
	if err != nil {
		return nil, err
	}
	limited := &io.LimitedReader{R: snapshotContextReader{ctx, raw}, N: int64(f.CompressedSize64)}
	var decoded io.Reader = limited
	var buffered *bufio.Reader
	var decompressor io.ReadCloser
	switch f.Method {
	case zip.Store:
		if f.CompressedSize64 != f.UncompressedSize64 {
			return nil, errors.New("invalid stored OSV member size")
		}
	case zip.Deflate:
		buffered = bufio.NewReader(limited)
		decompressor = flate.NewReader(buffered)
		decoded = decompressor
	default:
		return nil, errors.New("unsupported OSV compression")
	}
	data, readErr := io.ReadAll(io.LimitReader(snapshotContextReader{ctx, decoded}, int64(f.UncompressedSize64)+1))
	if decompressor != nil {
		closeErr := decompressor.Close()
		if readErr == nil {
			readErr = closeErr
		}
	}
	if readErr != nil {
		return nil, readErr
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if limited.N != 0 || (buffered != nil && buffered.Buffered() != 0) || uint64(len(data)) != f.UncompressedSize64 || crc32.ChecksumIEEE(data) != f.CRC32 {
		return nil, errors.New("corrupt or trailing OSV member bytes")
	}
	return data, nil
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
	if _, err := osvInventory(expected); err != nil {
		return nil, err
	}
	want := make(map[OSVSBOMPackage]bool, len(expected))
	for _, p := range expected {
		want[OSVSBOMPackage{"npm", p.Name, p.Version}] = true
	}
	return parseOSVInventoryReport(exit, raw, want, "package-lock.json", "lockfile", false)
}

// The shared parser verifies complete inventory and verdict shape. It does not
// establish the authenticity of a scanner or the completeness of its database.
func parseOSVInventoryReport(exit int, raw []byte, want map[OSVSBOMPackage]bool, filename, sourceType string, sbom bool) (*ScanResult, error) {
	if exit != 0 && exit != 1 {
		return nil, fmt.Errorf("OSV execution failed: exit %d", exit)
	}
	if err := validateOSVJSON(raw); err != nil {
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
		if string(l["summary"]) != "false" || (string(l["allowlist"]) != "null" && string(l["allowlist"]) != "[]") {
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
	if err != nil || osvString(origin["path"]) != "/input/"+filename || osvString(origin["type"]) != sourceType || len(packages) != len(want) {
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
		id := OSVSBOMPackage{osvString(info["ecosystem"]), osvString(info["name"]), osvString(info["version"])}
		if !want[id] {
			return nil, errors.New("unexpected OSV package")
		}
		if d, ok := info["deprecated"]; ok && string(d) != "false" {
			return nil, errors.New("unsupported OSV deprecated package verdict")
		}
		if p, ok := info["purl"]; ok {
			value := osvString(p)
			base, query, has := strings.Cut(value, "?")
			decoded, e := url.PathUnescape(base)
			if e != nil || decoded != id.purl() || (has && (sbom || query != "source=PUBLIC_REGISTRY")) {
				return nil, errors.New("OSV package URL identity mismatch")
			}
		} else if sbom {
			return nil, errors.New("missing SBOM report package URL")
		}
		if g, ok := pkg["dependency_groups"]; ok {
			groups, e := osvArray(g)
			if e != nil {
				return nil, e
			}
			for _, item := range groups {
				if !validOSVIdentity(osvString(item)) {
					return nil, errors.New("invalid OSV dependency group")
				}
			}
		}
		if g, ok := pkg["groups"]; ok {
			groups, e := osvArray(g)
			if e != nil {
				return nil, e
			}
			for _, item := range groups {
				if _, e = osvObject(item, "ids", "aliases", "max_severity"); e != nil {
					return nil, e
				}
			}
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
			findings = append(findings, Finding{Rule: rule, File: filename, Severity: SeverityHigh, Confidence: ConfidenceHigh, PackageName: id.Name, PackageVersion: id.Version, PackageEcosystem: id.Ecosystem, Message: "OSV advisory matched " + id.Name + "@" + id.Version})
		}
		if g, ok := pkg["groups"]; ok {
			groups, e := osvArray(g)
			if e != nil {
				return nil, e
			}
			grouped := map[string]bool{}
			for _, item := range groups {
				m, e := osvObject(item, "ids", "aliases", "max_severity")
				if e != nil {
					return nil, e
				}
				ids, e := osvArray(m["ids"])
				if e != nil || len(ids) == 0 {
					return nil, errors.New("invalid OSV advisory group")
				}
				for _, raw := range ids {
					id := osvString(raw)
					if !seen[id] || grouped[id] {
						return nil, errors.New("OSV group advisory mismatch")
					}
					grouped[id] = true
				}
				if raw, ok := m["aliases"]; ok {
					aliases, e := osvArray(raw)
					if e != nil {
						return nil, e
					}
					for _, a := range aliases {
						if !validOSVIdentity(osvString(a)) {
							return nil, errors.New("invalid OSV alias")
						}
					}
				}
				if raw, ok := m["max_severity"]; ok {
					var severity string
					if json.Unmarshal(raw, &severity) != nil || string(raw) == "null" {
						return nil, errors.New("invalid OSV severity metadata")
					}
					if !validOSVSeverity(severity) && !(sbom && severity == "") {
						return nil, errors.New("invalid OSV severity score")
					}
				}
			}
			if len(grouped) != len(seen) {
				return nil, errors.New("incomplete OSV advisory groups")
			}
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
