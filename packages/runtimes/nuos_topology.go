package runtimes

import (
	"fmt"
	"sort"
)

// NuOSCPUObservation describes a logical CPU from one advisory topology
// snapshot. Core identifiers are package-local; LLC identifiers are scoped
// to a package and NUMA node. Negative identities are unsupported.
type NuOSCPUObservation struct {
	CPU, Package, Core, Node, LLC int
}

// NuOSTopologyRecommendation is only a local, compact placement suggestion.
// It is not an affinity grant, resource reservation, admission receipt, or
// instruction to mutate cgroups. The existing trusted backend must
// independently validate fresh topology and enforce resource limits.
type NuOSTopologyRecommendation struct {
	CPUs               []int
	Package, Node, LLC int
	AdvisoryOnly       bool
}

type nuosCacheDomain struct{ pkg, node, llc int }
type nuosPhysicalCore struct{ pkg, core int }

// RecommendNuOSCPUs chooses one logical CPU per distinct physical core in a
// single NUMA/LLC domain. A complete snapshot of the explicitly allowed
// logical CPUs is required. It never silently uses SMT siblings or spans
// domains. This is a static locality heuristic, not a live load estimate.
func RecommendNuOSCPUs(allowed []int, observations []NuOSCPUObservation, requested int) (NuOSTopologyRecommendation, error) {
	const maxCPUs = 4096
	if requested < 1 || requested > 128 || len(allowed) < requested || len(allowed) > maxCPUs || len(observations) != len(allowed) {
		return NuOSTopologyRecommendation{}, fmt.Errorf("invalid or incomplete NuOS topology budget")
	}
	remaining := make(map[int]struct{}, len(allowed))
	for _, cpu := range allowed {
		if cpu < 0 || cpu >= maxCPUs {
			return NuOSTopologyRecommendation{}, fmt.Errorf("unsupported CPU identity")
		}
		if _, ok := remaining[cpu]; ok {
			return NuOSTopologyRecommendation{}, fmt.Errorf("duplicate allowed CPU")
		}
		remaining[cpu] = struct{}{}
	}
	domains := map[nuosCacheDomain]map[int]int{}
	cores := map[nuosPhysicalCore]nuosCacheDomain{}
	for _, o := range observations {
		if _, ok := remaining[o.CPU]; !ok || o.Package < 0 || o.Core < 0 || o.Node < 0 || o.LLC < 0 {
			return NuOSTopologyRecommendation{}, fmt.Errorf("invalid or duplicate CPU observation")
		}
		delete(remaining, o.CPU)
		domain := nuosCacheDomain{o.Package, o.Node, o.LLC}
		core := nuosPhysicalCore{o.Package, o.Core}
		if previous, ok := cores[core]; ok && previous != domain {
			return NuOSTopologyRecommendation{}, fmt.Errorf("inconsistent physical core topology")
		}
		cores[core] = domain
		if domains[domain] == nil {
			domains[domain] = map[int]int{}
		}
		if previous, ok := domains[domain][o.Core]; !ok || o.CPU < previous {
			domains[domain][o.Core] = o.CPU
		}
	}
	if len(remaining) != 0 {
		return NuOSTopologyRecommendation{}, fmt.Errorf("incomplete CPU observations")
	}
	keys := make([]nuosCacheDomain, 0, len(domains))
	for domain, cpus := range domains {
		if len(cpus) >= requested {
			keys = append(keys, domain)
		}
	}
	if len(keys) == 0 {
		return NuOSTopologyRecommendation{}, fmt.Errorf("no compact domain satisfies distinct-core request")
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if len(domains[a]) != len(domains[b]) {
			return len(domains[a]) > len(domains[b])
		}
		if a.node != b.node {
			return a.node < b.node
		}
		if a.pkg != b.pkg {
			return a.pkg < b.pkg
		}
		return a.llc < b.llc
	})
	chosen := keys[0]
	cpus := make([]int, 0, len(domains[chosen]))
	for _, cpu := range domains[chosen] {
		cpus = append(cpus, cpu)
	}
	sort.Ints(cpus)
	return NuOSTopologyRecommendation{CPUs: cpus[:requested], Package: chosen.pkg, Node: chosen.node, LLC: chosen.llc, AdvisoryOnly: true}, nil
}
