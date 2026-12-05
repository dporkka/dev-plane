package runtimes

import (
	"fmt"
	"math"
)

// NuOSWorkerPlan is an advisory projection of the existing runtime request.
// It is neither an admission receipt nor an assertion about host enforcement.
// No execution provider consumes this type.
type NuOSWorkerPlan struct {
	Profile                 string
	Target                  string
	CPUMax                  string
	MemoryMaxBytes          int64
	DiskQuotaBytes          int64
	WallTimeSeconds         int
	IsolatedNetworkRequired bool
	PrivateMountsRequired   bool
	RequiredEnforcement     []string
	ExecutionAuthorized     bool
}

// PlanNuOSWorker supports only offline, credential-free pilot workloads.
// ResourceLimits MB fields use the existing Nulang provider's MiB convention.
// A privileged backend must separately enforce every requirement, including
// disk quota and wall time (neither is a cgroup memory/CPU controller).
// A valid plan never authorizes execution or registers a provider.
func PlanNuOSWorker(profile, target string, limits ResourceLimits, caps RuntimeCapabilities) (NuOSWorkerPlan, error) {
	if profile != "compute" && profile != "build" {
		return NuOSWorkerPlan{}, fmt.Errorf("unsupported NuOS pilot profile")
	}
	switch target {
	case "linux-amd64-glibc", "linux-amd64-musl", "linux-arm64-glibc", "linux-arm64-musl":
	default:
		return NuOSWorkerPlan{}, fmt.Errorf("unsupported NuOS pilot target")
	}
	if caps.Network || len(caps.Secrets) > 0 {
		return NuOSWorkerPlan{}, fmt.Errorf("NuOS pilot does not support network or credential grants")
	}
	const mib = 1024 * 1024
	// Linux cgroup v2 cpu.max quota must be at least 1000 microseconds.
	if limits.CPUMillis < 10 || int64(limits.CPUMillis) > math.MaxInt64/100 ||
		limits.MemoryMB <= 0 || int64(limits.MemoryMB) > math.MaxInt64/mib ||
		limits.DiskMB <= 0 || int64(limits.DiskMB) > math.MaxInt64/mib ||
		limits.WallTimeSeconds <= 0 {
		return NuOSWorkerPlan{}, fmt.Errorf("invalid or unrepresentable NuOS resource limits")
	}
	return NuOSWorkerPlan{
		Profile: profile, Target: target,
		CPUMax:         fmt.Sprintf("%d 100000", int64(limits.CPUMillis)*100),
		MemoryMaxBytes: int64(limits.MemoryMB) * mib, DiskQuotaBytes: int64(limits.DiskMB) * mib,
		WallTimeSeconds:         limits.WallTimeSeconds,
		IsolatedNetworkRequired: true, PrivateMountsRequired: true,
		RequiredEnforcement: []string{"cpu.max", "memory.max", "disk-quota", "wall-time", "private-mounts", "isolated-network", "no-credential-injection"},
	}, nil
}
