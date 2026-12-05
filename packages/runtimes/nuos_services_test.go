package runtimes

import (
	"reflect"
	"strings"
	"testing"
)

func serviceFixture() (NuOSServiceManifest, map[string][]string) {
	return NuOSServiceManifest{Version: 1, Services: []NuOSService{
		{Name: "worker", Program: "worker-fixture", Required: []string{"monitor"}, Optional: []string{"logger"}, StopSeconds: 5},
		{Name: "monitor", Program: "monitor-fixture", StopSeconds: 5},
		{Name: "logger", Program: "logger-fixture", StopSeconds: 5},
	}}, map[string][]string{"worker-fixture": {"/usr/bin/sleep", "120"}, "monitor-fixture": {"/usr/bin/sleep", "120"}, "logger-fixture": {"/usr/bin/sleep", "120"}}
}

func TestNuOSServiceGraphAndDinit(t *testing.T) {
	m, c := serviceFixture()
	plan, err := RenderNuOSDinit(m, c)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Order, []string{"logger", "monitor", "worker"}) || plan.ExecutionAuthorized {
		t.Fatalf("bad plan: %+v", plan)
	}
	want := "type = process\ncommand = /usr/bin/sleep 120\nrestart = false\nstop-timeout = 5\ndepends-on = monitor\nwaits-for = logger\n"
	if plan.Files["worker"] != want {
		t.Fatalf("bad description: %q", plan.Files["worker"])
	}
	m.Services[0], m.Services[2] = m.Services[2], m.Services[0]
	again, err := RenderNuOSDinit(m, c)
	if err != nil || !reflect.DeepEqual(plan, again) {
		t.Fatalf("nondeterminism: %+v %v", again, err)
	}
}

func TestNuOSServiceRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(*NuOSServiceManifest, map[string][]string)
	}{
		{"version", func(m *NuOSServiceManifest, c map[string][]string) { m.Version = 0 }},
		{"missing", func(m *NuOSServiceManifest, c map[string][]string) { m.Services[0].Required = []string{"missing"} }},
		{"cycle", func(m *NuOSServiceManifest, c map[string][]string) { m.Services[1].Optional = []string{"worker"} }},
		{"duplicate", func(m *NuOSServiceManifest, c map[string][]string) { m.Services[1].Name = "worker" }},
		{"overlap", func(m *NuOSServiceManifest, c map[string][]string) { m.Services[0].Optional = []string{"monitor"} }},
		{"injected name", func(m *NuOSServiceManifest, c map[string][]string) { m.Services[0].Name = "worker\ncommand = /bin/sh" }},
		{"traversal", func(m *NuOSServiceManifest, c map[string][]string) { m.Services[0].Name = "../worker" }},
		{"unknown program", func(m *NuOSServiceManifest, c map[string][]string) { m.Services[0].Program = "unknown" }},
		{"injected argument", func(m *NuOSServiceManifest, c map[string][]string) {
			c["worker-fixture"] = []string{"/usr/bin/sleep", "120\nrestart = true"}
		}},
		{"shell expansion", func(m *NuOSServiceManifest, c map[string][]string) {
			c["worker-fixture"] = []string{"/usr/bin/sleep", "$HOME"}
		}},
		{"unsafe executable", func(m *NuOSServiceManifest, c map[string][]string) {
			c["worker-fixture"] = []string{"/usr/bin/../bin/sh"}
		}},
		{"timeout", func(m *NuOSServiceManifest, c map[string][]string) { m.Services[0].StopSeconds = 0 }},
		{"reserved", func(m *NuOSServiceManifest, c map[string][]string) { m.Services[0].Name = "boot" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, c := serviceFixture()
			tc.alter(&m, c)
			p, e := RenderNuOSDinit(m, c)
			if e == nil || !reflect.DeepEqual(p, NuOSDinitPlan{}) {
				t.Fatalf("accepted invalid input: %+v %v", p, e)
			}
		})
	}
}

func TestNuOSServiceNoShellOrAutomaticRestart(t *testing.T) {
	m, c := serviceFixture()
	p, e := RenderNuOSDinit(m, c)
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range p.Files {
		if strings.Contains(s, "/bin/sh") || !strings.Contains(s, "restart = false\n") {
			t.Fatal(s)
		}
	}
}
