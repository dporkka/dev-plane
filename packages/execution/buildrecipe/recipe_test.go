package buildrecipe

import (
	"encoding/json"
	"github.com/ai-dev-control-plane/execution"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func sample() Recipe {
	d := strings.Repeat("a", 64)
	return Recipe{Version: 1, Name: "demo", Source: d, Toolchain: d, Dependencies: d, Policy: d, Target: "linux-amd64-musl", Style: "go", Packages: []Package{{Name: "app", Requires: []string{"lib"}}, {Name: "lib"}}}
}
func TestDeterministicDependencyPlan(t *testing.T) {
	r := sample()
	order, err := r.Order()
	if err != nil || !reflect.DeepEqual(order, []string{"lib", "app"}) {
		t.Fatalf("%v %v", order, err)
	}
	a, err := r.Digest()
	if err != nil {
		t.Fatal(err)
	}
	r.Packages[0], r.Packages[1] = r.Packages[1], r.Packages[0]
	b, err := r.Digest()
	if err != nil || a != b {
		t.Fatalf("%s %s %v", a, b, err)
	}
}
func TestInvalidGraphs(t *testing.T) {
	for _, pkgs := range [][]Package{
		{{Name: "a", Requires: []string{"missing"}}},
		{{Name: "a", Requires: []string{"b"}}, {Name: "b", Requires: []string{"a"}}},
		{{Name: "a"}, {Name: "a"}}, {{Name: "a", Requires: []string{"a"}}},
		{{Name: "a"}, {Name: "b", Requires: []string{"a", "a"}}},
	} {
		r := sample()
		r.Packages = pkgs
		if _, err := r.Order(); err == nil {
			t.Fatalf("accepted %+v", pkgs)
		}
	}
}
func TestPhaseAuthorityNeverEscalates(t *testing.T) {
	parent, _ := execution.NewManifest(execution.Grant{Operation: "build", Resource: "demo", Revision: sample().Source}, execution.Grant{Operation: "network", Resource: "demo", Revision: sample().Source})
	requested, _ := execution.NewManifest(execution.Grant{Operation: "network", Resource: "demo", Revision: sample().Source})
	if _, err := PhaseAuthority("build", parent, requested); err == nil {
		t.Fatal("network allowed in build")
	}
	requested, _ = execution.NewManifest(execution.Grant{Operation: "build", Resource: "demo", Revision: sample().Source})
	if _, err := PhaseAuthority("build", parent, requested); err != nil {
		t.Fatal(err)
	}
	if _, err := PhaseAuthority("build", execution.Manifest{}, requested); err == nil {
		t.Fatal("escalated")
	}
	if _, err := PhaseAuthority("publish", parent, execution.Manifest{}); err == nil {
		t.Fatal("publication requires separate authority")
	}
}
func TestCheckpointBindsInputsAndOutput(t *testing.T) {
	r := sample()
	a, _ := r.Digest()
	k := Checkpoint{RecipeDigest: a, Phase: "build", Package: "app", InputDigest: strings.Repeat("b", 64), OutputDigest: strings.Repeat("c", 64)}
	id, err := k.Digest()
	if err != nil {
		t.Fatal(err)
	}
	k.OutputDigest = strings.Repeat("d", 64)
	other, err := k.Digest()
	if err != nil || id == other {
		t.Fatal("output not bound")
	}
	k.Phase = "publish"
	if _, err := k.Digest(); err == nil {
		t.Fatal("publication cached")
	}
}
func TestProfilesOffline(t *testing.T) {
	for _, style := range []string{"go", "rust"} {
		p, err := OfflineProfile(style)
		if err != nil || p.Network || len(p.Args) == 0 {
			t.Fatalf("%+v %v", p, err)
		}
	}
	if _, err := OfflineProfile("shell"); err == nil {
		t.Fatal("arbitrary shell accepted")
	}
}

func TestDecodeRejectsUnknownDuplicateAndNull(t *testing.T) {
	raw, _ := json.Marshal(sample())
	for _, bad := range []string{
		strings.Replace(string(raw), `"version":1`, `"version":1,"version":1`, 1),
		strings.Replace(string(raw), `"version":1`, `"Version":1`, 1),
		strings.Replace(string(raw), `"name":"app"`, `"name":"app","name":"app"`, 1),
		strings.Replace(string(raw), `"requires":["lib"]`, `"requires":null`, 1),
		string(raw) + " {}",
	} {
		if _, err := Decode(strings.NewReader(bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	if _, err := Decode(strings.NewReader(strings.ReplaceAll(string(raw), `"requires":null`, `"requires":[]`))); err != nil {
		t.Fatal(err)
	}
}

func TestAtomicCheckpointStore(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	d := strings.Repeat("a", 64)
	c := Checkpoint{RecipeDigest: d, Phase: "build", Package: "app", InputDigest: d, OutputDigest: d}
	id, err := c.Digest()
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := StoreCheckpoint(root, c); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	got, err := LoadCheckpoint(root, id)
	if err != nil || got != c {
		t.Fatalf("%+v %v", got, err)
	}
	if err := root.WriteFile(id+".json", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCheckpoint(root, id); err == nil {
		t.Fatal("corrupt checkpoint accepted")
	}
	if err := StoreCheckpoint(root, c); err == nil {
		t.Fatal("conflicting checkpoint silently replaced")
	}
}
