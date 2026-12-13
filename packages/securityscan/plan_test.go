package securityscan

import (
	"reflect"
	"testing"
)

func TestRecommendedScanners(t *testing.T) {
	for _, tc := range []struct{ paths, want []string }{
		{nil, []string{"gitleaks"}},
		{[]string{"apps/api/go.mod", "ui/package-lock.json", "worker/Cargo.lock", "python/requirements.txt"}, []string{"gitleaks", "osv-scanner", "gosec", "govulncheck", "cargo-deny", "bandit", "eslint-plugin-security"}},
		{[]string{"go.mod", "go.mod", "nested/go.mod"}, []string{"gitleaks", "osv-scanner", "gosec", "govulncheck"}},
		{[]string{"docs/package-lock.json.md", "vendor/example/go.mod", "node_modules/x/package-lock.json", "../go.mod", "/go.mod"}, []string{"gitleaks"}},
	} {
		if got := RecommendedScanners(tc.paths); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("paths %v: got %v want %v", tc.paths, got, tc.want)
		}
	}
}
