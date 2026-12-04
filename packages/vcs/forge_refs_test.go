package vcs

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func forgeFixture(provider ForgeKind) ForgeRefScope {
	return ForgeRefScope{Provider: provider, Instance: "forge-test", Tenant: "tenant-test", Repository: "acme/app", URL: "https://forge.example.test/acme/app.git"}
}

func TestForgeRefObservationProviders(t *testing.T) {
	for _, provider := range []ForgeKind{ForgeGitHub, ForgeGitea, ForgeNuggit} {
		t.Run(string(provider), func(t *testing.T) {
			scope := forgeFixture(provider)
			a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
			runner := &fakeRunner{results: []CommandResult{{Stdout: b + "\trefs/tags/v1\n" + a + "\trefs/heads/main\n"}}}
			reader := NewGitForgeRefReader(runner)
			got, err := reader.ReadRefs(context.Background(), scope, []string{"refs/heads/main", "refs/tags/v1", "refs/heads/missing"}, nil)
			if err != nil || got.Scope != scope || got.Refs["refs/heads/main"] != a || got.Refs["refs/tags/v1"] != b || len(got.Refs) != 2 || len(got.Requested) != 3 {
				t.Fatalf("observation %+v %v", got, err)
			}
			if len(runner.commands) != 1 || runner.commands[0].Name != "git" || !strings.Contains(strings.Join(runner.commands[0].Args, " "), "ls-remote --refs -- ") {
				t.Fatalf("unexpected transport: %+v", runner.commands)
			}
		})
	}
}

func TestForgeRefObservationRejectsUntrustedOrMalformed(t *testing.T) {
	a := strings.Repeat("a", 40)
	tests := []struct{ name, url, ref, stdout string }{
		{"credentials", "https://secret@forge.example.test/acme/app.git", "refs/heads/main", ""},
		{"external helper", "ext::unexpected", "refs/heads/main", ""},
		{"query credentials", "https://forge.example.test/acme/app.git?token=x", "refs/heads/main", ""},
		{"wildcard", "https://forge.example.test/acme/app.git", "refs/heads/*", ""},
		{"malformed oid", "https://forge.example.test/acme/app.git", "refs/heads/main", "bad\trefs/heads/main\n"},
		{"unexpected ref", "https://forge.example.test/acme/app.git", "refs/heads/main", a + "\trefs/heads/other\n"},
		{"duplicate ref", "https://forge.example.test/acme/app.git", "refs/heads/main", a + "\trefs/heads/main\n" + a + "\trefs/heads/main\n"},
		{"zero oid", "https://forge.example.test/acme/app.git", "refs/heads/main", strings.Repeat("0", 40) + "\trefs/heads/main\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scope := forgeFixture(ForgeNuggit)
			scope.URL = tt.url
			r := &fakeRunner{results: []CommandResult{{Stdout: tt.stdout}}}
			if _, err := NewGitForgeRefReader(r).ReadRefs(context.Background(), scope, []string{tt.ref}, nil); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
	r := &fakeRunner{errs: []error{errors.New("transport failed")}}
	if _, err := NewGitForgeRefReader(r).ReadRefs(context.Background(), forgeFixture(ForgeNuggit), []string{"refs/heads/main"}, nil); err == nil {
		t.Fatal("transport error is not absence")
	}
}

func TestForgeRefReconciliationIsAdvisoryAndScoped(t *testing.T) {
	scope := forgeFixture(ForgeNuggit)
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	before := ForgeRefObservation{Scope: scope, Requested: []string{"refs/heads/main", "refs/heads/new", "refs/heads/old"}, Refs: map[string]string{"refs/heads/main": a, "refs/heads/old": a}}
	after := ForgeRefObservation{Scope: scope, Requested: []string{"refs/heads/old", "refs/heads/main", "refs/heads/new"}, Refs: map[string]string{"refs/heads/main": b, "refs/heads/new": a}}
	changes, err := CompareForgeRefObservations(before, after)
	if err != nil || len(changes) != 3 || changes[0].Ref != "refs/heads/main" || changes[0].Before != a || changes[0].After != b || changes[1].Before != "" || changes[2].After != "" {
		t.Fatalf("changes=%+v err=%v", changes, err)
	}
	after.Scope.Tenant = "other"
	if _, err := CompareForgeRefObservations(before, after); err == nil {
		t.Fatal("cross-tenant observation")
	}
	after.Scope = scope
	after.Requested = []string{"refs/heads/main"}
	if _, err := CompareForgeRefObservations(before, after); err == nil {
		t.Fatal("incomplete comparison")
	}
}
