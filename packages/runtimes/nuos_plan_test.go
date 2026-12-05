package runtimes

import (
	"reflect"
	"testing"
)

func TestNuOSOfflineWorkerPlan(t *testing.T) {
	limits := ResourceLimits{CPUMillis: 1500, MemoryMB: 512, DiskMB: 2048, WallTimeSeconds: 60}
	for _, profile := range []string{"compute", "build"} {
		for _, target := range []string{"linux-amd64-glibc", "linux-amd64-musl", "linux-arm64-glibc", "linux-arm64-musl"} {
			p, err := PlanNuOSWorker(profile, target, limits, RuntimeCapabilities{})
			if err != nil {
				t.Fatal(err)
			}
			if p.Profile != profile || p.Target != target || p.CPUMax != "150000 100000" || p.MemoryMaxBytes != 536870912 || p.DiskQuotaBytes != 2147483648 || p.WallTimeSeconds != 60 || !p.IsolatedNetworkRequired || !p.PrivateMountsRequired || p.ExecutionAuthorized {
				t.Fatalf("unexpected advisory plan: %+v", p)
			}
			if !reflect.DeepEqual(p.RequiredEnforcement, []string{"cpu.max", "memory.max", "disk-quota", "wall-time", "private-mounts", "isolated-network", "no-credential-injection"}) {
				t.Fatalf("missing enforcement: %+v", p)
			}
		}
	}
}

func TestNuOSOfflineWorkerPlanRejectsUnsupportedInputs(t *testing.T) {
	valid := ResourceLimits{CPUMillis: 1000, MemoryMB: 256, DiskMB: 512, WallTimeSeconds: 30}
	for _, tc := range []struct {
		name, profile, target string
		limits                ResourceLimits
		caps                  RuntimeCapabilities
	}{
		{"unknown profile", "server", "linux-amd64-musl", valid, RuntimeCapabilities{}},
		{"freebsd not implemented", "build", "freebsd-amd64", valid, RuntimeCapabilities{}},
		{"network grant", "build", "linux-amd64-musl", valid, RuntimeCapabilities{Network: true}},
		{"secret grant", "compute", "linux-amd64-musl", valid, RuntimeCapabilities{Secrets: []string{"fixture"}}},
		{"zero CPU", "compute", "linux-amd64-musl", ResourceLimits{MemoryMB: 256, DiskMB: 512, WallTimeSeconds: 30}, RuntimeCapabilities{}},
		{"negative memory", "compute", "linux-amd64-musl", ResourceLimits{CPUMillis: 1000, MemoryMB: -1, DiskMB: 512, WallTimeSeconds: 30}, RuntimeCapabilities{}},
		{"zero disk", "compute", "linux-amd64-musl", ResourceLimits{CPUMillis: 1000, MemoryMB: 256, WallTimeSeconds: 30}, RuntimeCapabilities{}},
		{"zero deadline", "compute", "linux-amd64-musl", ResourceLimits{CPUMillis: 1000, MemoryMB: 256, DiskMB: 512}, RuntimeCapabilities{}},
		{"unrepresentable CPU or memory", "build", "linux-amd64-musl", ResourceLimits{CPUMillis: int(^uint(0) >> 1), MemoryMB: int(^uint(0) >> 1), DiskMB: 512, WallTimeSeconds: 30}, RuntimeCapabilities{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := PlanNuOSWorker(tc.profile, tc.target, tc.limits, tc.caps)
			if err == nil || !reflect.DeepEqual(p, NuOSWorkerPlan{}) {
				t.Fatalf("unexpected successful/partial plan: %+v %v", p, err)
			}
		})
	}
}
