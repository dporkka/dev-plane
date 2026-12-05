//go:build linux

package securityscan

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOSVReportRejectsIncompleteOrContradictoryVerdicts(t *testing.T) {
	clean := `{"results":[{"source":{"path":"/input/package-lock.json","type":"lockfile"},"packages":[{"package":{"name":"ansi-html","version":"0.0.8","ecosystem":"npm"}}]}]}`
	positive := strings.Replace(clean, `"ecosystem":"npm"}}`, `"ecosystem":"npm"},"vulnerabilities":[{"id":"GHSA-whgm-jr23-g3j9"}]}`, 1)
	expected := []OSVPackage{{Name: "ansi-html", Version: "0.0.8"}}
	for _, tc := range []struct {
		name   string
		exit   int
		report string
		ok     bool
		count  int
	}{
		{"clean", 0, clean, true, 0}, {"finding", 1, positive, true, 1}, {"missing database", 127, `{"results":[]}`, false, 0}, {"empty report", 0, `{"results":[]}`, false, 0}, {"null results", 0, `{"results":null}`, false, 0}, {"malformed", 0, `{`, false, 0}, {"exit disagreement", 0, positive, false, 0}, {"false finding exit", 1, clean, false, 0}, {"wrong inventory", 0, strings.Replace(clean, "0.0.8", "0.0.7", 1), false, 0}, {"wrong path", 0, strings.Replace(clean, "package-lock.json", "other.json", 1), false, 0}, {"duplicate results", 0, strings.Replace(clean, `"results":`, `"results":[],"results":`, 1), false, 0}, {"unknown verdict field", 0, strings.Replace(clean, `"ecosystem":"npm"}}`, `"ecosystem":"npm"},"unexpected_verdict":[]}`, 1), false, 0},
		{"unicode alias", 1, strings.Replace(positive, `"GHSA-whgm-jr23-g3j9"}]`, `"GHSA-whgm-jr23-g3j9"}],"vulnerabilitieſ":[]`, 1), false, 0},
		{"unknown package field", 0, strings.Replace(clean, `"ecosystem":"npm"`, `"ecosystem":"npm","deprecatd":true`, 1), false, 0},
		{"null deprecated", 0, strings.Replace(clean, `"ecosystem":"npm"`, `"ecosystem":"npm","deprecated":null`, 1), false, 0},
		{"null vulnerabilities", 0, strings.Replace(clean, `"ecosystem":"npm"}}`, `"ecosystem":"npm"},"vulnerabilities":null}`, 1), false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, e := parseOSVNPMReport(tc.exit, []byte(tc.report), expected)
			if (e == nil) != tc.ok {
				t.Fatalf("unexpected verdict: %v", e)
			}
			if tc.ok && r.Summary.Total != tc.count {
				t.Fatal("wrong finding count")
			}
		})
	}
}

func TestOSVRealPinnedOfflineFixture(t *testing.T) {
	root := os.Getenv("DEVPLANE_OSV_TEST_FIXTURE")
	exe := os.Getenv("DEVPLANE_OSV_TEST_BINARY")
	if root == "" || exe == "" {
		t.Skip("requires independently verified offline fixture")
	}
	db, err := os.ReadFile(filepath.Join(root, "database/osv-scalibr/npm/all.zip"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewHostScannerCatalog([]HostScannerEntry{{Name: "osv-scanner", License: "Apache-2.0", ExecutablePath: exe, ExecutableSHA256: "fb7dab19a8bd9bbe5c3189f09d4b7ee1820c9553a23bac202648a56efd2f6ee8", ProvenanceSHA256: "94a50851eb29a0f202b5d2fcc52de56e1c1a8469564774e8505fe2accbfb10b9", Args: osvNPMArgs(), Timeout: 20 * time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode, version string
		findings      int
	}{{"clean", "0.0.8", 0}, {"positive", "0.0.7", 1}, {"early-in-range", "0.0.1", 1}, {"inside-range", "0.0.6", 1}, {"before-fixed-prerelease", "0.0.8-alpha.1", 1}, {"above-fixed", "0.0.9", 0}, {"later-major", "1.0.0", 0}} {
		t.Run(tc.mode, func(t *testing.T) {
			var b []byte
			var e error
			if tc.mode == "clean" || tc.mode == "positive" {
				b, e = os.ReadFile(filepath.Join(root, tc.mode, "package-lock.json"))
			} else {
				// Synthetic inventory versions derived from the unmodified upstream
				// GHSA-whgm-jr23-g3j9 fixture: introduced 0, fixed 0.0.8 (SEMVER).
				b, e = json.Marshal(map[string]any{"name": "range-boundary-fixture", "version": "1.0.0", "lockfileVersion": 3, "packages": map[string]any{"": map[string]any{"dependencies": map[string]string{"ansi-html": tc.version}}, "node_modules/ansi-html": map[string]string{"version": tc.version}}})
			}
			if e != nil {
				t.Fatal(e)
			}
			files := []SnapshotFile{{Path: "package-lock.json", Data: b}}
			d, e := SnapshotSHA256(files)
			if e != nil {
				t.Fatal(e)
			}
			p := OSVNPMInput{SnapshotSHA256: d, DatabaseSHA256: "d732cd2ce38a41171534027c424262a501680b08b00dd9374c417e6f401e8989", ExpectedPackages: []OSVPackage{{Name: "ansi-html", Version: tc.version}}}
			r, e := c.RunOSVNPM(context.Background(), p, files, db)
			if e != nil {
				t.Fatal(e)
			}
			if r.Scan.Summary.Total != tc.findings || r.Execution.DatabaseSHA256 != p.DatabaseSHA256 {
				t.Fatal("wrong fixture verdict")
			}
			if tc.findings > 0 && (r.Scan.Findings[0].Rule != "GHSA-whgm-jr23-g3j9" || r.Scan.Findings[0].PackageName != "ansi-html" || r.Scan.Findings[0].PackageVersion != tc.version) {
				t.Fatal("unexpected advisory")
			}
			pub, priv, e := ed25519.GenerateKey(rand.Reader)
			if e != nil {
				t.Fatal(e)
			}
			z, e := zip.NewReader(bytes.NewReader(db), int64(len(db)))
			if e != nil {
				t.Fatal(e)
			}
			var expanded int64
			for _, f := range z.File {
				expanded += int64(f.UncompressedSize64)
			}
			now := time.Now().UTC()
			m := DatabaseSnapshotManifest{Version: 1, Source: "https://example.invalid/npm/all.zip", Generation: "fixture-2", SHA256: p.DatabaseSHA256, CompressedBytes: int64(len(db)), ExpandedBytes: expanded, Records: len(z.File), IssuedAt: now, ExpiresAt: now.Add(time.Minute)}
			raw, e := json.Marshal(m)
			if e != nil {
				t.Fatal(e)
			}
			sig := ed25519.Sign(priv, append([]byte(databaseManifestDomain), raw...))
			dir := t.TempDir()
			if e = os.Chmod(dir, 0700); e != nil {
				t.Fatal(e)
			}
			prepared, e := PrepareDatabaseSnapshot(context.Background(), dir, bytes.NewReader(db), raw, sig, DatabaseSnapshotPolicy{Source: m.Source, PublicKey: pub, MaxCompressedBytes: 1 << 20, MaxExpandedBytes: 1 << 20, MaxRecords: 100, MaxAge: time.Hour})
			if e != nil {
				t.Fatal(e)
			}
			defer func() { _ = prepared.Close() }()
			pin := DatabaseExecutionPin{Generation: m.Generation, ManifestSHA256: DatabaseAuthorizationSHA256(raw, pub)}
			actual, e := c.RunPreparedOSVNPM(context.Background(), p, files, prepared, pin)
			if e != nil {
				t.Fatal(e)
			}
			if actual.Scan.Summary.Total != tc.findings || actual.Execution.DatabaseSHA256 != p.DatabaseSHA256 || actual.Execution.PolicySHA256 == r.Execution.PolicySHA256 {
				t.Fatal("prepared fixture not bound to separate execution policy")
			}
			wrong := pin
			wrong.Generation = "old"
			if _, e = c.RunPreparedOSVNPM(context.Background(), p, files, prepared, wrong); e == nil {
				t.Fatal("old generation admitted")
			}
			wrong = pin
			wrong.ManifestSHA256 = strings.Repeat("a", 64)
			if _, e = c.RunPreparedOSVNPM(context.Background(), p, files, prepared, wrong); e == nil {
				t.Fatal("wrong authority pin admitted")
			}
			if _, e = c.Run(context.Background(), "osv-scanner", d, files); e == nil {
				t.Fatal("generic OSV path admitted")
			}
			badDB := []byte("not an OSV archive")
			badDigest := sha256.Sum256(badDB)
			badPin := p
			badPin.DatabaseSHA256 = hex.EncodeToString(badDigest[:])
			if _, e = c.RunOSVNPM(context.Background(), badPin, files, badDB); e == nil {
				t.Fatal("malformed database with matching digest admitted")
			}
			p.DatabaseSHA256 = strings.Repeat("0", 64)
			if _, e = c.RunOSVNPM(context.Background(), p, files, db); e == nil {
				t.Fatal("wrong database admitted")
			}
		})
	}
}
