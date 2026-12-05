package runtimes

import (
	"fmt"
	"strconv"
	"strings"
)

// NuOSCgroupObservation contains raw cumulative kernel counters and an
// instantaneous gauge. It is not a usage delta, reservation or billing receipt.
// Samples are not atomic; the caller must bind them to a verified cgroup
// identity and lifecycle before deriving deltas.
type NuOSCgroupObservation struct {
	CPUUsageMicroseconds uint64
	CPUThrottledPeriods  uint64
	MemoryCurrentBytes   uint64
	MemoryPeakBytes      uint64
	Tasks                uint64
}

func nuosCounter(s string) (uint64, error) {
	s = strings.TrimSpace(s)
	if len(s) == 0 || len(s) > 20 {
		return 0, fmt.Errorf("invalid counter length")
	}
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return 0, fmt.Errorf("invalid counter")
		}
	}
	return strconv.ParseUint(s, 10, 64)
}

// ParseNuOSCgroupObservation decodes bounded cgroup v2 counter snapshots.
// An absent required counter is unavailable, never a fabricated zero.
func ParseNuOSCgroupObservation(cpu, current, peak, pids string) (NuOSCgroupObservation, error) {
	if len(cpu) > 8192 || len(current) > 64 || len(peak) > 64 || len(pids) > 64 {
		return NuOSCgroupObservation{}, fmt.Errorf("counter snapshot too large")
	}
	values := map[string]uint64{}
	for _, line := range strings.Split(strings.TrimSpace(cpu), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			return NuOSCgroupObservation{}, fmt.Errorf("malformed cpu.stat")
		}
		if _, ok := values[f[0]]; ok {
			return NuOSCgroupObservation{}, fmt.Errorf("duplicate cpu.stat field")
		}
		n, e := nuosCounter(f[1])
		if e != nil {
			return NuOSCgroupObservation{}, e
		}
		values[f[0]] = n
	}
	usage, ok := values["usage_usec"]
	if !ok {
		return NuOSCgroupObservation{}, fmt.Errorf("missing usage_usec")
	}
	throttled, ok := values["nr_throttled"]
	if !ok {
		return NuOSCgroupObservation{}, fmt.Errorf("missing nr_throttled")
	}
	cur, e := nuosCounter(current)
	if e != nil {
		return NuOSCgroupObservation{}, e
	}
	peakBytes, e := nuosCounter(peak)
	if e != nil || cur > peakBytes {
		return NuOSCgroupObservation{}, fmt.Errorf("invalid memory peak")
	}
	count, e := nuosCounter(pids)
	if e != nil {
		return NuOSCgroupObservation{}, e
	}
	return NuOSCgroupObservation{CPUUsageMicroseconds: usage, CPUThrottledPeriods: throttled, MemoryCurrentBytes: cur, MemoryPeakBytes: peakBytes, Tasks: count}, nil
}
