//go:build linux

package securityscan

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"runtime/debug"
	"testing"
)

func TestGoArtifactDependencyInventory(t *testing.T) {
	path := os.Getenv("DEVPLANE_GO_ARTIFACT_FIXTURE")
	if path == "" {
		t.Skip("requires offline built Go fixture")
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(raw)
	pin := hex.EncodeToString(h[:])
	r, e := BuildGoDependencySBOM(raw, pin)
	if e != nil {
		t.Fatal(e)
	}
	if r.ArtifactSHA256 != pin || r.MainModule != "example.invalid/qualification" || r.MainVersion != "(devel)" || len(r.Packages) != 1 || r.Packages[0] != (OSVSBOMPackage{"Go", "golang.org/x/mod", "0.38.0"}) || r.GoVersion == "" {
		t.Fatalf("wrong artifact inventory %+v", r)
	}
	if _, e = BuildGoDependencySBOM(raw, "0000000000000000000000000000000000000000000000000000000000000000"); e == nil {
		t.Fatal("wrong artifact pin accepted")
	}
	if reportPath := os.Getenv("DEVPLANE_GO_ARTIFACT_REPORT"); reportPath != "" {
		report, e := os.ReadFile(reportPath)
		if e != nil {
			t.Fatal(e)
		}
		verdict, e := ValidateOSVSBOMVerdict(0, r.SBOM, r.SBOMSHA256, r.Packages, report)
		if e != nil || len(verdict.Findings) != 0 {
			t.Fatal("retained fixture verdict mismatch", e)
		}
	}
	out := os.Getenv("DEVPLANE_GO_ARTIFACT_SBOM_OUT")
	if out != "" {
		if e = os.WriteFile(out, r.SBOM, 0600); e != nil {
			t.Fatal(e)
		}
	}
}

func TestGoArtifactBuildInfoUnsupported(t *testing.T) {
	for _, tc := range []struct {
		name string
		dep  *debug.Module
	}{{"replacement", &debug.Module{Path: "golang.org/x/mod", Version: "v0.38.0", Replace: &debug.Module{Path: "../local"}}}, {"missing sum", &debug.Module{Path: "golang.org/x/mod", Version: "v0.38.0"}}, {"invalid version", &debug.Module{Path: "golang.org/x/mod", Version: "(devel)", Sum: "h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}}} {
		t.Run(tc.name, func(t *testing.T) {
			info := &debug.BuildInfo{GoVersion: "go1.25.11", Main: debug.Module{Path: "example.invalid/qualification"}, Deps: []*debug.Module{tc.dep}}
			if _, e := goDependencyPackages(info); e == nil {
				t.Fatal("unsupported dependency accepted")
			}
		})
	}
}

func TestGoMainOnlyInventory(t *testing.T) {
	info := &debug.BuildInfo{GoVersion: "go1.26.8", Main: debug.Module{Path: "example.invalid/main", Version: "v1.2.3"}}
	r, e := goDependencyPackages(info)
	if e != nil || r == nil || len(r) != 0 {
		t.Fatal("valid empty third-party inventory rejected", e)
	}
	if _, e = goDependencyPackages(nil); e == nil {
		t.Fatal("absent build information accepted")
	}
}

func TestGoMainOnlyArtifact(t *testing.T) {
	path := os.Getenv("DEVPLANE_GO_MAIN_ONLY_FIXTURE")
	if path == "" {
		t.Skip("requires offline main-only Go artifact")
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(raw)
	r, e := BuildGoDependencySBOM(raw, hex.EncodeToString(h[:]))
	if e != nil {
		t.Fatal(e)
	}
	if r.MainModule != "example.invalid/mainonly" || r.MainVersion != "(devel)" || len(r.Packages) != 0 || r.GoVersion == "" {
		t.Fatalf("unexpected main-only inventory: %+v", r)
	}
	if _, e = ValidateOSVSBOMVerdict(0, r.SBOM, r.SBOMSHA256, r.Packages, []byte(`{"results":[]}`)); e == nil {
		t.Fatal("empty third-party inventory yielded clean verdict")
	}
}
