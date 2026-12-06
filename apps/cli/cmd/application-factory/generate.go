package main

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed templates/*.txt
var templates embed.FS

type templatePin struct {
	Path   string `json:"path"`
	Source string `json:"source"`
	SHA256 string `json:"sha256"`
}
type provider struct {
	Step            string        `json:"step"`
	ID              string        `json:"provider"`
	Version         string        `json:"version"`
	Readiness       string        `json:"readiness"`
	ContractVersion int           `json:"contract_version"`
	Templates       []templatePin `json:"templates"`
}
type generatedFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}
type GenerationReceipt struct {
	Version       int             `json:"version"`
	Workspace     string          `json:"workspace"`
	PlanSHA256    string          `json:"plan_sha256"`
	TreeSHA256    string          `json:"tree_sha256"`
	Providers     []provider      `json:"providers"`
	Files         []generatedFile `json:"files"`
	Qualification string          `json:"qualification"`
}

func providerRegistry() []provider {
	return []provider{
		fastifyCandidate(),
		{"database", "postgres", "1.0.0", "scaffold-only", 1, []templatePin{
			{"migrations/001_bootstrap.sql", "templates/001_bootstrap.sql.txt", "eba1cbe38ddbc63d44b9a04d6235c8df081940c68970ef44296a58f55397404c"},
		}},
		{"backend", "go", "1.0.0", "scaffold-only", 1, []templatePin{
			{"go.mod", "templates/go.mod.txt", "6959ade8d940f3f019dabff73b547aeb15d3ee8737ca64f32f65fbd036627aad"},
			{"main.go", "templates/main.go.txt", "2ebc427b8c68162e32fa6e88b785795d74d91406dc4082ddf6122f1ced79642d"},
			{"main_test.go", "templates/main_test.go.txt", "ef3e41e96b0c74d59fabb1923225edf7ce68c545bb536f532ed11e3f3df2f2de"},
			{"README.md", "templates/README.md.txt", "10c6a3138ed394f6b3363aba05975a480acca8399188cb62798bc964b7e48758"},
		}},
		{"backend", "go", "1.1.0", "scaffold-with-ui", 1, []templatePin{
			{"go.mod", "templates/go.mod.txt", "6959ade8d940f3f019dabff73b547aeb15d3ee8737ca64f32f65fbd036627aad"},
			{"main.go", "templates/main-syntyr.go.txt", "ae5655a78cb8ec6ccd342e33d29367f7285040a9f09572d5c2615ac79a326390"},
			{"main_test.go", "templates/main_test.go.txt", "ef3e41e96b0c74d59fabb1923225edf7ce68c545bb536f532ed11e3f3df2f2de"},
			{"README.md", "templates/README.md.txt", "10c6a3138ed394f6b3363aba05975a480acca8399188cb62798bc964b7e48758"},
		}},
		{"ui", "syntyr", "0.3.0-alpha.5", "public-scaffold-only", 1, []templatePin{
			{"web/syntyr.css", "templates/syntyr.css.txt", "da465516fddf8f9d851738b265c1b55ccba6d53140f146eb19a864bc7dde194d"},
			{"web/SYNTYR-LICENSE.txt", "templates/syntyr-license.txt", "42f56369ac06362dbfe433d2d50b178bf74c369a55ea22337ab40fd9433521bf"},
			{"web/SYNTYR-PROVENANCE.json", "templates/syntyr-provenance.json.txt", "02252a9167e2444d744798d5150919dea403fa0a0779cd63beecacab44c9d804"},
			{"ui.go", "templates/ui.go.txt", "8d3448a983b042b2342132d18d6af31fbe65e97c16dfe746d8ac745e33e891d7"},
			{"ui_test.go", "templates/ui_test.go.txt", "ce1d2df6913a05e55b82560635134684e2f6d7d1f06e45f0b775dd123abb2b37"},
			{"web/index.html", "templates/index.html.txt", "adfc86c53fb2dad1161e273777a5976b0c5040e7e591466a6ea3fc8edd1cc603"},
		}},
		{"qualification", "dev-plane", "1.0.0", "contract-only", 1, []templatePin{
			{"devplane.yaml", "templates/devplane.yaml.txt", "79dba3dfd1f56629c4f94ac2b769652c6e096ae776af317f3db85cb4b8774a28"},
		}},
		{"deployment-plan", "local", "1.0.0", "plan-only", 1, []templatePin{}},
	}
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
func verifyPin(pin templatePin, data []byte) error {
	if digest(data) != pin.SHA256 {
		return fmt.Errorf("template digest mismatch: %s", pin.Source)
	}
	return nil
}

func generate(in io.Reader, parent string) (GenerationReceipt, error) {
	p, err := plan(in)
	if err != nil {
		return GenerationReceipt{}, err
	}
	r, files, err := renderPlan(p)
	if err != nil {
		return GenerationReceipt{}, err
	}
	paths := make([]string, 0, len(r.Files))
	for _, f := range r.Files {
		paths = append(paths, f.Path)
	}
	// The parent is chosen by the local caller, never the manifest.
	// All generation happens inside a fresh, private directory.
	if parent == "" {
		return GenerationReceipt{}, fmt.Errorf("workspace parent required")
	}
	parent, err = filepath.Abs(parent)
	if err != nil {
		return GenerationReceipt{}, err
	}
	workspace, err := os.MkdirTemp(parent, "application-factory-")
	if err != nil {
		return GenerationReceipt{}, err
	}
	complete := false
	defer func() {
		if !complete {
			_ = os.RemoveAll(workspace)
		}
	}()
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return GenerationReceipt{}, err
	}
	defer func() { _ = root.Close() }()
	for _, name := range paths {
		if dir := filepath.Dir(name); dir != "." {
			if err = root.MkdirAll(dir, 0700); err != nil {
				return GenerationReceipt{}, err
			}
		}
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return GenerationReceipt{}, err
		}
		_, writeErr := f.Write(files[name])
		closeErr := f.Close()
		if writeErr != nil {
			return GenerationReceipt{}, writeErr
		}
		if closeErr != nil {
			return GenerationReceipt{}, closeErr
		}
	}
	r.Workspace = workspace
	complete = true
	return r, nil
}

func reservedGoModuleName(name string) bool {
	switch name {
	case "con", "prn", "aux", "nul":
		return true
	}
	return len(name) == 4 && (strings.HasPrefix(name, "com") || strings.HasPrefix(name, "lpt")) && name[3] >= '1' && name[3] <= '9'
}

// renderPlan derives only trusted embedded content; it never touches the filesystem.
func renderPlan(p Plan) (GenerationReceipt, map[string][]byte, error) {
	// The manifest slug is also a Go module path element. Go rejects
	// reserved Windows device names even on other operating systems.
	if reservedGoModuleName(p.Name) {
		return GenerationReceipt{}, nil, fmt.Errorf("application name is a reserved Go module path element: %s", p.Name)
	}
	planBytes, err := json.Marshal(p)
	if err != nil {
		return GenerationReceipt{}, nil, err
	}
	r := GenerationReceipt{Version: 1, PlanSHA256: digest(planBytes), Qualification: "pending"}
	files := map[string][]byte{}
	registry := providerRegistry()
	goVersion := "1.0.0"
	for _, step := range p.Steps {
		if step.ID == "ui" && step.Provider == "syntyr" {
			goVersion = "1.1.0"
		}
	}
	for _, s := range p.Steps {
		var found *provider
		for i := range registry {
			candidate := &registry[i]
			if candidate.Step == s.ID && candidate.ID == s.Provider {
				if s.ID == "backend" && s.Provider == "go" && candidate.Version != goVersion {
					continue
				}
				found = candidate
				break
			}
		}
		if found == nil || found.ContractVersion != p.Version {
			return GenerationReceipt{}, nil, fmt.Errorf("provider unavailable for generation: %s/%s", s.ID, s.Provider)
		}
		if found.Readiness == "review-required" {
			return GenerationReceipt{}, nil, fmt.Errorf("provider review required: %s/%s", s.ID, s.Provider)
		}
		r.Providers = append(r.Providers, *found)
		for _, pin := range found.Templates {
			if _, ok := files[pin.Path]; ok {
				return GenerationReceipt{}, nil, fmt.Errorf("duplicate output: %s", pin.Path)
			}
			if !filepath.IsLocal(pin.Path) {
				return GenerationReceipt{}, nil, fmt.Errorf("unsafe output path: %s", pin.Path)
			}
			data, err := templates.ReadFile(pin.Source)
			if err != nil {
				return GenerationReceipt{}, nil, err
			}
			if err = verifyPin(pin, data); err != nil {
				return GenerationReceipt{}, nil, err
			}
			if pin.Path == "web/syntyr.css" || pin.Path == "web/SYNTYR-LICENSE.txt" || pin.Path == "web/SYNTYR-PROVENANCE.json" {
				files[pin.Path] = data
			} else {
				files[pin.Path] = []byte(strings.ReplaceAll(string(data), "{{name}}", p.Name))
			}
		}
	}
	paths := make([]string, 0, len(files))
	for name := range files {
		paths = append(paths, name)
	}
	sort.Strings(paths)
	for _, name := range paths {
		r.Files = append(r.Files, generatedFile{name, digest(files[name])})
	}
	tree, err := json.Marshal(r.Files)
	if err != nil {
		return GenerationReceipt{}, nil, err
	}
	r.TreeSHA256 = digest(tree)
	return r, files, nil
}
