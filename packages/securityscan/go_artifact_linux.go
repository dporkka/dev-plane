//go:build linux

package securityscan

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"runtime/debug"
	"sort"
	"strings"
)

// GoDependencySBOM covers only third-party modules in a digest-pinned Go
// executable's build information. Main module and toolchain remain explicit
// separate obligations, not clean findings. Trusted build provenance must
// authenticate the artifact: embedded metadata alone is not authoritative.
type GoDependencySBOM struct {
	ArtifactSHA256, MainModule, MainVersion, GoVersion, SBOMSHA256 string
	Packages                                                       []OSVSBOMPackage
	SBOM                                                           []byte
}

func goDependencyPackages(info *debug.BuildInfo) ([]OSVSBOMPackage, error) {
	if info == nil || !validOSVIdentity(info.Main.Path) || info.Main.Replace != nil || !validOSVIdentity(info.GoVersion) || len(info.Deps) > 10000 {
		return nil, errors.New("unsupported Go artifact build information")
	}
	result := make([]OSVSBOMPackage, 0, len(info.Deps))
	seen := map[string]bool{}
	for _, d := range info.Deps {
		if d == nil || d.Replace != nil || d.Path == info.Main.Path || seen[d.Path] {
			return nil, errors.New("unsupported or duplicate Go module dependency")
		}
		v, ok := strings.CutPrefix(d.Version, "v")
		p := OSVSBOMPackage{"Go", d.Path, v}
		sum, has := strings.CutPrefix(d.Sum, "h1:")
		digest, e := base64.StdEncoding.Strict().DecodeString(sum)
		if !ok || !validOSVSBOMPackage(p) || !has || e != nil || len(digest) != 32 {
			return nil, errors.New("missing Go dependency identity or module checksum")
		}
		seen[d.Path] = true
		result = append(result, p)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, nil
}

// BuildGoDependencySBOM reads an exact static ELF without executing it and
// generates the narrow SBOM format consumed by ValidateOSVSBOMVerdict.
// An empty third-party inventory is not a clean verdict: the report validator
// intentionally refuses empty inventories. Main module and toolchain still
// require separate qualification. No claim of build provenance is made.
func BuildGoDependencySBOM(raw []byte, expectedSHA256 string) (*GoDependencySBOM, error) {
	if len(raw) == 0 || len(raw) > maxScannerBinary || !validSHA256(expectedSHA256) {
		return nil, errors.New("invalid Go artifact bounds or pin")
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != expectedSHA256 {
		return nil, errors.New("mismatched Go artifact digest")
	}
	if err := validateStaticScanner(raw); err != nil {
		return nil, err
	}
	info, err := buildinfo.Read(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("unavailable Go artifact build information")
	}
	packages, err := goDependencyPackages(info)
	if err != nil {
		return nil, err
	}
	components := make([]map[string]string, 0, len(packages))
	for _, p := range packages {
		components = append(components, map[string]string{"type": "library", "name": p.Name, "version": p.Version, "purl": p.purl()})
	}
	sbom, err := json.Marshal(map[string]any{"bomFormat": "CycloneDX", "specVersion": "1.5", "version": 1, "components": components})
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256(sbom)
	mainVersion := info.Main.Version
	if mainVersion == "" {
		mainVersion = "(unknown)"
	}
	return &GoDependencySBOM{MainVersion: mainVersion, ArtifactSHA256: expectedSHA256, MainModule: info.Main.Path, GoVersion: info.GoVersion, SBOMSHA256: hex.EncodeToString(h[:]), Packages: packages, SBOM: sbom}, nil
}
