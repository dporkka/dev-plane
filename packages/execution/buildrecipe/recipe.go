// Package buildrecipe defines advisory, versioned build plans. No recipe
// confers execution, network, credential or publication authority.
package buildrecipe

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"

	"github.com/ai-dev-control-plane/execution"
)

type Recipe struct {
	Version      int       `json:"version"`
	Name         string    `json:"name"`
	Source       string    `json:"source_sha256"`
	Toolchain    string    `json:"toolchain_sha256"`
	Dependencies string    `json:"dependencies_sha256"`
	Policy       string    `json:"policy_sha256"`
	Target       string    `json:"target"`
	Style        string    `json:"style"`
	Packages     []Package `json:"packages"`
}
type Package struct {
	Name     string   `json:"name"`
	Requires []string `json:"requires"`
}

var slug = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
var digest = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (r Recipe) Order() ([]string, error) {
	if r.Version != 1 || !slug.MatchString(r.Name) || !digest.MatchString(r.Source) || !digest.MatchString(r.Toolchain) || !digest.MatchString(r.Dependencies) || !digest.MatchString(r.Policy) {
		return nil, fmt.Errorf("invalid recipe identity or pins")
	}
	switch r.Target {
	case "linux-amd64-glibc", "linux-arm64-glibc", "linux-amd64-musl", "linux-arm64-musl", "freebsd-amd64":
	default:
		return nil, fmt.Errorf("unsupported target")
	}
	if _, err := OfflineProfile(r.Style); err != nil {
		return nil, err
	}
	if len(r.Packages) == 0 || len(r.Packages) > 256 {
		return nil, fmt.Errorf("package count outside 1..256")
	}
	graph := make(map[string][]string, len(r.Packages))
	for _, p := range r.Packages {
		if _, ok := graph[p.Name]; ok || !slug.MatchString(p.Name) || len(p.Requires) > 256 {
			return nil, fmt.Errorf("invalid or duplicate package")
		}
		graph[p.Name] = p.Requires
	}
	indegree := map[string]int{}
	dependents := map[string][]string{}
	for n, deps := range graph {
		indegree[n] = len(deps)
		seen := map[string]bool{}
		for _, d := range deps {
			if _, ok := graph[d]; !ok || d == n || seen[d] {
				return nil, fmt.Errorf("invalid dependency %q for %q", d, n)
			}
			seen[d] = true
			dependents[d] = append(dependents[d], n)
		}
	}
	out := make([]string, 0, len(graph))
	for len(out) < len(graph) {
		ready := []string{}
		for n, count := range indegree {
			if count == 0 {
				ready = append(ready, n)
			}
		}
		if len(ready) == 0 {
			return nil, fmt.Errorf("dependency cycle")
		}
		sort.Strings(ready)
		n := ready[0]
		delete(indegree, n)
		out = append(out, n)
		for _, d := range dependents[n] {
			indegree[d]--
		}
	}
	return out, nil
}

func hash(domain string, v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write([]byte(domain + "\x00"))
	h.Write(raw)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (r Recipe) Digest() (string, error) {
	if _, err := r.Order(); err != nil {
		return "", err
	}
	r.Packages = append([]Package(nil), r.Packages...)
	for i := range r.Packages {
		r.Packages[i].Requires = append([]string{}, r.Packages[i].Requires...)
		sort.Strings(r.Packages[i].Requires)
	}
	sort.Slice(r.Packages, func(i, j int) bool { return r.Packages[i].Name < r.Packages[j].Name })
	return hash("dev-plane/build-recipe/v1", r)
}

// PhaseAuthority restricts requested exact grants before delegating from an
// independently admitted execution manifest. It cannot grant new authority.
func PhaseAuthority(phase string, parent, requested execution.Manifest) (execution.Manifest, error) {
	allowed := map[string]map[string]bool{
		"fetch":   {"fetch": true, "network": true},
		"prepare": {"prepare": true},
		"build":   {"build": true},
		"test":    {"test": true},
		"package": {"package": true},
		"verify":  {"verify": true},
	}
	ops, ok := allowed[phase]
	if !ok {
		return execution.Manifest{}, fmt.Errorf("unsupported or separately authorized phase")
	}
	for _, g := range requested.Grants {
		if !ops[g.Operation] {
			return execution.Manifest{}, fmt.Errorf("operation not permitted in %s", phase)
		}
	}
	return parent.Delegate(requested)
}

type Checkpoint struct {
	RecipeDigest string `json:"recipe_sha256"`
	Phase        string `json:"phase"`
	Package      string `json:"package"`
	InputDigest  string `json:"input_sha256"`
	OutputDigest string `json:"output_sha256"`
}

// Digest identifies verified content only; it is neither a completion receipt
// nor evidence that artifacts exist. Publication is never reusable.
func (c Checkpoint) Digest() (string, error) {
	switch c.Phase {
	case "fetch", "prepare", "build", "test", "package", "verify":
	default:
		return "", fmt.Errorf("invalid checkpoint phase")
	}
	if !slug.MatchString(c.Package) || !digest.MatchString(c.RecipeDigest) || !digest.MatchString(c.InputDigest) || !digest.MatchString(c.OutputDigest) {
		return "", fmt.Errorf("invalid checkpoint identity")
	}
	return hash("dev-plane/build-checkpoint/v1", c)
}

type Profile struct {
	Network     bool
	Args        []string
	Environment []string
}

// OfflineProfile returns intended commands, not a sandbox. Callers must enforce
// network isolation and provide pinned, verified dependency caches.
func OfflineProfile(style string) (Profile, error) {
	switch style {
	case "go":
		return Profile{Args: []string{"go", "build", "-mod=vendor", "-trimpath", "./..."}, Environment: []string{"GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off"}}, nil
	case "rust":
		return Profile{Args: []string{"cargo", "build", "--frozen", "--offline", "--locked"}, Environment: []string{"CARGO_NET_OFFLINE=true"}}, nil
	default:
		return Profile{}, fmt.Errorf("unsupported build style")
	}
}
