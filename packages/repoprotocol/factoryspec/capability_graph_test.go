package factoryspec

import "testing"

func TestCapabilityGraphValidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		deps  map[string][]string
		valid bool
	}{
		{"current-catalog", CapabilityDependencies(), true},
		{"known-root", map[string][]string{"example": {"backend", "database"}}, true},
		{"unknown-dependency", map[string][]string{"example": {"not-present"}}, false},
		{"cycle", map[string][]string{"a": {"b"}, "b": {"a"}}, false},
		{"self-cycle", map[string][]string{"a": {"a"}}, false},
		{"duplicate-dependency", map[string][]string{"a": {"backend", "backend"}}, false},
		{"reserved-step-collision", map[string][]string{"backend": {}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateCapabilityGraph(tc.deps)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
		})
	}
}
