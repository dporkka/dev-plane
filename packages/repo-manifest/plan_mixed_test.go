package repomanifest

import (
	"reflect"
	"testing"
)

func TestRustMixedMappedAndUnmappedChangesRetainFullFallback(t *testing.T) {
	manifest, err := Parse([]byte(`{
      "schema_version":1,
      "commands":{"lint":{"run":"cargo fmt --all -- --check"},"test":{"run":"cargo test --locked --workspace"},"build":{"run":"cargo build --locked --workspace"}},
      "validation":{"fallback_checks":["lint","test","build"]},
      "components":{
        "core":{"paths":["crates/core/src/**"],"checks":{"test":{"run":"cargo test --locked -p core"}}},
        "consumer":{"paths":["crates/consumer/src/**"],"depends_on":["core"],"checks":{"test":{"run":"cargo test --locked -p consumer"}}}
      }
    }`))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := manifest.PlanChecks([]string{"crates/core/src/lib.rs", "Cargo.lock"})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, check := range plan.Checks {
		got = append(got, check.Kind+":"+check.Command.Run)
	}
	want := []string{"lint:cargo fmt --all -- --check", "test:cargo test --locked --workspace", "test:cargo test --locked -p consumer", "test:cargo test --locked -p core", "build:cargo build --locked --workspace"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mixed change omitted fallback or scoped checks: got %v want %v", got, want)
	}
	if !reflect.DeepEqual(plan.AffectedComponents, []string{"consumer", "core"}) {
		t.Fatalf("lost affected scope: %v", plan.AffectedComponents)
	}
	scoped, err := manifest.PlanChecks([]string{"crates/core/src/lib.rs"})
	if err != nil {
		t.Fatal(err)
	}
	if len(scoped.Checks) != 2 {
		t.Fatalf("known-only change should stay targeted: %v", scoped.Checks)
	}
}

func TestMixedFallbackDeduplicatesIdenticalScopedCommand(t *testing.T) {
	manifest, err := Parse([]byte(`{"schema_version":1,"commands":{"test":{"run":"cargo test --locked --workspace"}},"components":{"core":{"paths":["src/**"],"checks":{"test":{"run":"cargo test --locked --workspace"}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := manifest.PlanChecks([]string{"src/lib.rs", "Cargo.lock"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Checks) != 1 {
		t.Fatalf("duplicate fallback command: %v", plan.Checks)
	}
}
