package securityscan

import (
	"path"
	"strings"
)

// RecommendedScanners returns an advisory plan from repository-relative tracked
// paths. It neither resolves executables nor grants permission to execute them.
// Callers should supply the full tracked tree, not only changed files.
func RecommendedScanners(paths []string) []string {
	var goProject, rust, python, js bool
	for _, p := range paths {
		if p == "" || path.IsAbs(p) || path.Clean(p) != p || strings.Contains(p, `\`) {
			continue
		}
		skip := false
		for _, component := range strings.Split(p, "/") {
			switch component {
			case "..", ".git", "vendor", "node_modules", "target", ".venv":
				skip = true
			}
		}
		if skip {
			continue
		}
		switch path.Base(p) {
		case "go.mod", "go.sum":
			goProject = true
		case "Cargo.toml", "Cargo.lock":
			rust = true
		case "pyproject.toml", "requirements.txt", "poetry.lock", "uv.lock", "Pipfile.lock":
			python = true
		case "package.json", "package-lock.json", "npm-shrinkwrap.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb":
			js = true
		}
	}
	plan := []string{"gitleaks"}
	if goProject || rust || python || js {
		plan = append(plan, "osv-scanner")
	}
	if goProject {
		plan = append(plan, "gosec", "govulncheck")
	}
	if rust {
		plan = append(plan, "cargo-deny")
	}
	if python {
		plan = append(plan, "bandit")
	}
	if js {
		plan = append(plan, "eslint-plugin-security")
	}
	return plan
}
