//go:build linux

package securityscan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestOSVSBOMInventoryContract(t *testing.T) {
	raw := []byte(`{"bomFormat":"CycloneDX","specVersion":"1.5","version":1,"components":[{"type":"library","name":"ansi-html","version":"0.0.8","purl":"pkg:npm/ansi-html@0.0.8"},{"type":"library","name":"django","version":"2.2.24","purl":"pkg:pypi/django@2.2.24"},{"type":"library","name":"github.com/opencontainers/runc","version":"1.1.0","purl":"pkg:golang/github.com/opencontainers/runc@1.1.0"}]}`)
	expected := []OSVSBOMPackage{{"npm", "ansi-html", "0.0.8"}, {"PyPI", "django", "2.2.24"}, {"Go", "github.com/opencontainers/runc", "1.1.0"}}
	h := sha256.Sum256(raw)
	pin := hex.EncodeToString(h[:])
	pkgs := []map[string]any{}
	for _, p := range expected {
		typ := map[string]string{"npm": "npm", "PyPI": "pypi", "Go": "golang"}[p.Ecosystem]
		pkgs = append(pkgs, map[string]any{"package": map[string]string{"ecosystem": p.Ecosystem, "name": p.Name, "version": p.Version, "purl": "pkg:" + typ + "/" + p.Name + "@" + p.Version}})
	}
	report := func(rows []map[string]any, source string) []byte {
		b, e := json.Marshal(map[string]any{"results": []any{map[string]any{"source": map[string]string{"path": source, "type": "sbom"}, "packages": rows}}})
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	good := report(pkgs, "/input/fixture.cdx.json")
	r, e := ValidateOSVSBOMVerdict(0, raw, pin, expected, good)
	if e != nil || r == nil || len(r.Findings) != 0 {
		t.Fatal("complete exact inventory rejected", e)
	}
	for _, tc := range []struct {
		name     string
		sbom     []byte
		digest   string
		expected []OSVSBOMPackage
		report   []byte
		exit     int
	}{
		{"wrong digest", raw, "0000000000000000000000000000000000000000000000000000000000000000", expected, good, 0},
		{"incomplete independent inventory", raw, pin, expected[:2], good, 0},
		{"missing report package", raw, pin, expected, report(pkgs[:2], "/input/fixture.cdx.json"), 0},
		{"duplicate report package", raw, pin, expected, report([]map[string]any{pkgs[0], pkgs[1], pkgs[1]}, "/input/fixture.cdx.json"), 0},
		{"wrong source", raw, pin, expected, report(pkgs, "/input/other.cdx.json"), 0},
		{"unexplained finding exit", raw, pin, expected, good, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, e := ValidateOSVSBOMVerdict(tc.exit, tc.sbom, tc.digest, tc.expected, tc.report); e == nil {
				t.Fatal("inconsistent verdict accepted")
			}
		})
	}
}

func TestOSVSBOMRetainedRealReports(t *testing.T) {
	root := os.Getenv("DEVPLANE_OSV_MIXED_FIXTURE")
	if root == "" {
		t.Skip("requires retained upstream scanner fixtures")
	}
	b, e := os.ReadFile(filepath.Join(root, "matching-results.json"))
	if e != nil {
		t.Fatal(e)
	}
	var rows []struct {
		Case      string
		Exit      int
		Inventory [][]string
		Expected  [][]string
	}
	if e = json.Unmarshal(b, &rows); e != nil || len(rows) != 6 {
		t.Fatal("unexpected retained fixture set", e)
	}
	for _, row := range rows {
		t.Run(row.Case, func(t *testing.T) {
			sbom, e := os.ReadFile(filepath.Join(root, row.Case, "fixture.cdx.json"))
			if e != nil {
				t.Fatal(e)
			}
			raw, e := os.ReadFile(filepath.Join(root, row.Case, "report.json"))
			if e != nil {
				t.Fatal(e)
			}
			expected := []OSVSBOMPackage{}
			for _, p := range row.Inventory {
				eco := "PyPI"
				switch p[0] {
				case "ansi-html":
					eco = "npm"
				case "github.com/opencontainers/runc":
					eco = "Go"
				}
				expected = append(expected, OSVSBOMPackage{eco, p[0], p[1]})
			}
			h := sha256.Sum256(sbom)
			r, e := ValidateOSVSBOMVerdict(row.Exit, sbom, hex.EncodeToString(h[:]), expected, raw)
			if e != nil {
				t.Fatal(e)
			}
			if len(r.Findings) != len(row.Expected) {
				t.Fatal("incorrect finding count")
			}
			want := map[[3]string]bool{}
			for _, f := range row.Expected {
				want[[3]string{f[0], f[1], f[2]}] = true
			}
			for _, f := range r.Findings {
				key := [3]string{f.PackageName, f.PackageVersion, f.Rule}
				if !want[key] || f.PackageEcosystem == "" || f.SeverityBasis != "conservative-policy" {
					t.Fatal("unexpected finding identity", f)
				}
				delete(want, key)
			}
			if len(want) != 0 {
				t.Fatal("missing expected findings", want)
			}
		})
	}
}

func TestOSVSBOMWithdrawnRetainedReport(t *testing.T) {
	root := os.Getenv("DEVPLANE_OSV_MIXED_FIXTURE")
	if root == "" {
		t.Skip("requires retained upstream scanner fixtures")
	}
	dir := filepath.Join(root, "withdrawn-research")
	sbom, e := os.ReadFile(filepath.Join(dir, "input", "fixture.cdx.json"))
	if e != nil {
		t.Fatal(e)
	}
	report, e := os.ReadFile(filepath.Join(dir, "report.json"))
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(sbom)
	r, e := ValidateOSVSBOMVerdict(0, sbom, hex.EncodeToString(h[:]), []OSVSBOMPackage{{"npm", "ua-parser-js", "0.7.29"}}, report)
	if e != nil || len(r.Findings) != 0 {
		t.Fatal("withdrawn fixture verdict mismatch", e)
	}
}

func FuzzOSVSBOMVerdict(f *testing.F) {
	sbom := []byte(`{"bomFormat":"CycloneDX","specVersion":"1.5","version":1,"components":[{"type":"library","name":"ansi-html","version":"0.0.8","purl":"pkg:npm/ansi-html@0.0.8"}]}`)
	h := sha256.Sum256(sbom)
	pin := hex.EncodeToString(h[:])
	want := []OSVSBOMPackage{{"npm", "ansi-html", "0.0.8"}}
	f.Add([]byte(`{"results":[{"source":{"path":"/input/fixture.cdx.json","type":"sbom"},"packages":[{"package":{"name":"ansi-html","version":"0.0.8","ecosystem":"npm","purl":"pkg:npm/ansi-html@0.0.8"}}]}]}`), 0)
	f.Add([]byte(`{"results":[]}`), 1)
	f.Fuzz(func(t *testing.T, report []byte, exit int) {
		if len(report) > 1<<20 {
			t.Skip()
		}
		r, e := ValidateOSVSBOMVerdict(exit, sbom, pin, want, report)
		if e != nil {
			return
		}
		if (exit == 0 && len(r.Findings) != 0) || (exit == 1 && len(r.Findings) == 0) || (exit != 0 && exit != 1) {
			t.Fatal("inconsistent accepted verdict")
		}
		for _, item := range r.Findings {
			if item.PackageName != "ansi-html" || item.PackageVersion != "0.0.8" || item.PackageEcosystem != "npm" {
				t.Fatal("unexpected accepted identity")
			}
		}
	})
}

func TestOSVSBOMStructuralIdentity(t *testing.T) {
	fixture := func(p OSVSBOMPackage, purl string) map[string]string {
		return map[string]string{"type": "library", "name": p.Name, "version": p.Version, "purl": purl}
	}
	marshal := func(x any) []byte {
		b, e := json.Marshal(x)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	run := func(expected []OSVSBOMPackage, components []map[string]string, urls []string) error {
		sbom := marshal(map[string]any{"bomFormat": "CycloneDX", "specVersion": "1.5", "version": 1, "components": components})
		h := sha256.Sum256(sbom)
		rows := []any{}
		for i, p := range expected {
			rows = append(rows, map[string]any{"package": map[string]string{"name": p.Name, "version": p.Version, "ecosystem": p.Ecosystem, "purl": urls[i]}})
		}
		report := marshal(map[string]any{"results": []any{map[string]any{"source": map[string]string{"path": "/input/fixture.cdx.json", "type": "sbom"}, "packages": rows}}})
		_, e := ValidateOSVSBOMVerdict(0, sbom, hex.EncodeToString(h[:]), expected, report)
		return e
	}
	p := OSVSBOMPackage{"npm", "ansi-html", "0.0.8"}
	good := p.purl()
	for _, bad := range []string{"pkg%3Anpm%2Fansi-html%400.0.8", "pkg:npm/ansi-html%400.0.8"} {
		t.Run(bad, func(t *testing.T) {
			if e := run([]OSVSBOMPackage{p}, []map[string]string{fixture(p, bad)}, []string{good}); e == nil {
				t.Fatal("malformed SBOM PURL accepted")
			}
			if e := run([]OSVSBOMPackage{p}, []map[string]string{fixture(p, good)}, []string{bad}); e == nil {
				t.Fatal("malformed report PURL accepted")
			}
		})
	}
	scoped := OSVSBOMPackage{"npm", "@scope/pkg", "1.2.3"}
	if e := run([]OSVSBOMPackage{scoped}, []map[string]string{fixture(scoped, "pkg:npm/%40scope/pkg@1.2.3")}, []string{scoped.purl()}); e != nil {
		t.Fatal("scoped name encoding rejected", e)
	}
	if e := run([]OSVSBOMPackage{scoped}, []map[string]string{fixture(scoped, "pkg:npm/%40scope%2Fpkg@1.2.3")}, []string{scoped.purl()}); e == nil {
		t.Fatal("encoded namespace delimiter accepted")
	}
	a, b := OSVSBOMPackage{"PyPI", "django", "2.2"}, OSVSBOMPackage{"PyPI", "django", "2.2.0"}
	if e := run([]OSVSBOMPackage{a, b}, []map[string]string{fixture(a, a.purl()), fixture(b, b.purl())}, []string{a.purl(), b.purl()}); e == nil {
		t.Fatal("equivalent PyPI releases double counted")
	}
}
