package readiness

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestInspectReportsReadyWhenCriticalAndAdvisorySignalsExist(t *testing.T) {
	repo := fstest.MapFS{
		"package.json":             {Data: []byte(`{"scripts":{"test":"vitest","lint":"eslint .","build":"vite build"}}`)},
		"pnpm-lock.yaml":           {Data: []byte("lockfileVersion: '9.0'")},
		"Dockerfile":               {Data: []byte("FROM golang:1.26")},
		".github/workflows/ci.yml": {Data: []byte("name: ci")},
		".github/CODEOWNERS":       {Data: []byte("* @platform")},
		"README.md":                {Data: []byte("# repo")},
		"CONTRIBUTING.md":          {Data: []byte("# contributing")},
		"AGENTS.md":                {Data: []byte("# instructions")},
	}

	report, err := Inspect(repo)
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if report.Status != StatusReady {
		t.Fatalf("Inspect().Status = %q, want %q", report.Status, StatusReady)
	}
}

func TestInspectBlocksNodeRepositoryWithoutLockfile(t *testing.T) {
	repo := fstest.MapFS{
		"package.json": {Data: []byte(`{"scripts":{"test":"vitest","lint":"eslint ."}}`)},
		"README.md":    {Data: []byte("# repo")},
	}

	report, err := Inspect(repo)
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	check := findCheck(t, report, "dependencies")
	if check.Status != StatusBlocked {
		t.Fatalf("dependencies status = %q, want %q", check.Status, StatusBlocked)
	}
	if report.Status != StatusBlocked {
		t.Fatalf("overall status = %q, want %q", report.Status, StatusBlocked)
	}
}

func TestInspectBlocksRepositoryWithoutDeterministicTestCommand(t *testing.T) {
	repo := fstest.MapFS{
		"go.mod":    {Data: []byte("module example.com/repo\n\ngo 1.23\n")},
		"go.sum":    {Data: []byte("example checksum")},
		"README.md": {Data: []byte("# repo")},
	}

	report, err := Inspect(repo)
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	check := findCheck(t, report, "verification")
	if check.Status != StatusBlocked {
		t.Fatalf("verification status = %q, want %q", check.Status, StatusBlocked)
	}
}

func TestInspectUsesAttentionWhenCriticalChecksPassButAdvisorySignalsAreMissing(t *testing.T) {
	repo := fstest.MapFS{
		"go.mod":   {Data: []byte("module example.com/repo\n\ngo 1.23\n")},
		"go.sum":   {Data: []byte("example checksum")},
		"Makefile": {Data: []byte("test:\n\tgo test ./...\n\nlint:\n\tgo vet ./...\n")},
	}

	report, err := Inspect(repo)
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if report.Status != StatusAttention {
		t.Fatalf("Inspect().Status = %q, want %q", report.Status, StatusAttention)
	}
}

func findCheck(t *testing.T, report Report, id string) Check {
	t.Helper()
	for _, check := range report.Checks {
		if check.ID == id {
			return check
		}
	}
	t.Fatalf("check %q not found", id)
	return Check{}
}

func TestInspectWoodpeckerWorkflowDirectory(t *testing.T) {
	for _, tt := range []struct {
		name  string
		files []string
		want  Status
	}{
		{"direct workflows", []string{".woodpecker/quality.yml", ".woodpecker/browser.yaml"}, StatusReady},
		{"root yml", []string{".woodpecker.yml"}, StatusReady},
		{"root yaml", []string{".woodpecker.yaml"}, StatusReady},
		{"nested ignored", []string{".woodpecker/templates/test.yaml"}, StatusAttention},
		{"non-yaml ignored", []string{".woodpecker/README.md", ".woodpecker/test.json"}, StatusAttention},
		{"dagger definition alone", []string{"dagger.json", ".dagger/main.go"}, StatusAttention},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := fstest.MapFS{
				"Makefile": {Data: []byte("test:\n\tgo test ./...\nlint:\n\tgo vet ./...\n")},
				"go.mod":   {Data: []byte("module example.com/repo\n")},
				"go.sum":   {Data: []byte("fixture")},
			}
			for _, name := range tt.files {
				repo[name] = &fstest.MapFile{Data: []byte("fixture")}
			}
			report, err := Inspect(repo)
			if err != nil {
				t.Fatal(err)
			}
			check := findCheck(t, report, "ci")
			if check.Status != tt.want {
				t.Fatalf("ci status = %q; want %q; evidence %v", check.Status, tt.want, check.Evidence)
			}
			if tt.want == StatusAttention && len(check.Evidence) != 0 {
				t.Fatalf("unexpected evidence: %v", check.Evidence)
			}
		})
	}
}

func TestInspectIgnoresWoodpeckerWorkflowSymlink(t *testing.T) {
	repo := fstest.MapFS{
		".woodpecker/quality.yaml": {Mode: fs.ModeSymlink | 0777, Data: []byte("../shared.yaml")},
		"shared.yaml":              {Data: []byte("steps: []")},
	}
	report, err := Inspect(repo)
	if err != nil {
		t.Fatal(err)
	}
	check := findCheck(t, report, "ci")
	if check.Status != StatusAttention || len(check.Evidence) != 0 {
		t.Fatalf("symlink is not a regular workflow: %+v", check)
	}
}
