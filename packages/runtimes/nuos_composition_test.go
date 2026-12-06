package runtimes

import (
	"reflect"
	"testing"
)

func TestNuOSCompositionUsesExistingResourceAndServicePlans(t *testing.T) {
	manifest, catalog := serviceFixture()
	limits := ResourceLimits{CPUMillis: 1000, MemoryMB: 256, DiskMB: 512, WallTimeSeconds: 30}
	profile := NuOSSystemProfile{Version: 1, WorkerProfile: "compute", Target: "linux-amd64-musl", Limits: limits, MaxServices: len(manifest.Services), Services: manifest}
	got, err := PlanNuOSSystem(profile, catalog, RuntimeCapabilities{})
	if err != nil {
		t.Fatal(err)
	}
	worker, err := PlanNuOSWorker(profile.WorkerProfile, profile.Target, limits, RuntimeCapabilities{})
	if err != nil {
		t.Fatal(err)
	}
	services, err := RenderNuOSDinit(manifest, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Worker, worker) || !reflect.DeepEqual(got.Services, services) || got.ExecutionAuthorized || got.Worker.ExecutionAuthorized || got.Services.ExecutionAuthorized {
		t.Fatalf("composition changed existing authority: %+v", got)
	}
}
func TestNuOSCompositionRejectsInvalidBoundsAndNeverReturnsPartialPlan(t *testing.T) {
	manifest, catalog := serviceFixture()
	valid := NuOSSystemProfile{Version: 1, WorkerProfile: "compute", Target: "linux-amd64-musl", Limits: ResourceLimits{CPUMillis: 1000, MemoryMB: 256, DiskMB: 512, WallTimeSeconds: 30}, MaxServices: len(manifest.Services), Services: manifest}
	for _, tc := range []struct {
		name  string
		alter func(*NuOSSystemProfile)
		caps  RuntimeCapabilities
	}{
		{"version", func(p *NuOSSystemProfile) { p.Version = 2 }, RuntimeCapabilities{}},
		{"zero cap", func(p *NuOSSystemProfile) { p.MaxServices = 0 }, RuntimeCapabilities{}},
		{"over cap", func(p *NuOSSystemProfile) { p.MaxServices = len(manifest.Services) - 1 }, RuntimeCapabilities{}},
		{"unbounded cap", func(p *NuOSSystemProfile) { p.MaxServices = 129 }, RuntimeCapabilities{}},
		{"invalid resource", func(p *NuOSSystemProfile) { p.Limits.MemoryMB = 0 }, RuntimeCapabilities{}},
		{"network", func(p *NuOSSystemProfile) {}, RuntimeCapabilities{Network: true}},
		{"invalid graph", func(p *NuOSSystemProfile) { p.Services.Version = 2 }, RuntimeCapabilities{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := valid
			tc.alter(&profile)
			got, err := PlanNuOSSystem(profile, catalog, tc.caps)
			if err == nil || !reflect.DeepEqual(got, NuOSSystemPlan{}) {
				t.Fatalf("partial or authorized plan: %+v %v", got, err)
			}
		})
	}
}
