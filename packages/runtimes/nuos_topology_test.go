package runtimes

import (
	"reflect"
	"testing"
)

func TestNuOSTopologyCompactPhysicalCores(t *testing.T) {
	allowed := []int{7, 9, 2, 4, 10, 11}
	topo := []NuOSCPUObservation{
		{CPU: 7, Package: 0, Core: 1, Node: 0, LLC: 3},
		{CPU: 9, Package: 0, Core: 1, Node: 0, LLC: 3},
		{CPU: 2, Package: 0, Core: 2, Node: 0, LLC: 3},
		{CPU: 4, Package: 0, Core: 2, Node: 0, LLC: 3},
		{CPU: 10, Package: 1, Core: 0, Node: 1, LLC: 8},
		{CPU: 11, Package: 1, Core: 0, Node: 1, LLC: 8},
	}
	got, err := RecommendNuOSCPUs(allowed, topo, 2)
	if err != nil || !reflect.DeepEqual(got.CPUs, []int{2, 7}) || got.Node != 0 || got.LLC != 3 || !got.AdvisoryOnly {
		t.Fatalf("got %+v err=%v", got, err)
	}
	// Input order is not authority and must not alter the recommendation.
	for i, j := 0, len(topo)-1; i < j; i, j = i+1, j-1 {
		topo[i], topo[j] = topo[j], topo[i]
	}
	second, err := RecommendNuOSCPUs(allowed, topo, 2)
	if err != nil || !reflect.DeepEqual(got, second) {
		t.Fatalf("nondeterministic: %+v, %v", second, err)
	}
	if _, err := RecommendNuOSCPUs(allowed, topo, 3); err == nil {
		t.Fatal("must not silently use SMT or span domains")
	}
}

func TestNuOSTopologyRejectsIncompleteOrAmbiguousObservations(t *testing.T) {
	a := NuOSCPUObservation{CPU: 0, Package: 0, Core: 0, Node: 0, LLC: 0}
	b := NuOSCPUObservation{CPU: 1, Package: 0, Core: 1, Node: 0, LLC: 0}
	cases := []struct {
		name     string
		allowed  []int
		observed []NuOSCPUObservation
		count    int
	}{
		{"empty", nil, nil, 1},
		{"duplicate allowed", []int{0, 0}, []NuOSCPUObservation{a}, 1},
		{"missing", []int{0, 1}, []NuOSCPUObservation{a}, 1},
		{"duplicate observation", []int{0, 1}, []NuOSCPUObservation{a, a}, 1},
		{"outside allowed", []int{0}, []NuOSCPUObservation{a, b}, 1},
		{"unknown domain", []int{0}, []NuOSCPUObservation{{CPU: 0, Node: -1}}, 1},
		{"invalid cpu", []int{-1}, []NuOSCPUObservation{{CPU: -1}}, 1},
		{"inconsistent core", []int{0, 1}, []NuOSCPUObservation{a, {CPU: 1, Package: 0, Core: 0, Node: 1, LLC: 1}}, 1},
		{"zero requested", []int{0}, []NuOSCPUObservation{a}, 0},
		{"oversized requested", []int{0}, []NuOSCPUObservation{a}, 129},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := RecommendNuOSCPUs(c.allowed, c.observed, c.count)
			if err == nil || len(got.CPUs) != 0 || got.AdvisoryOnly {
				t.Fatalf("partial or successful recommendation: %+v err=%v", got, err)
			}
		})
	}
}

func TestNuOSTopologyPrefersCapacityThenStableDomain(t *testing.T) {
	topo := []NuOSCPUObservation{
		{CPU: 1, Package: 0, Core: 1, Node: 0, LLC: 1}, {CPU: 2, Package: 0, Core: 2, Node: 0, LLC: 1},
		{CPU: 5, Package: 1, Core: 1, Node: 1, LLC: 2}, {CPU: 6, Package: 1, Core: 2, Node: 1, LLC: 2}, {CPU: 7, Package: 1, Core: 3, Node: 1, LLC: 2},
	}
	got, err := RecommendNuOSCPUs([]int{7, 6, 5, 2, 1}, topo, 2)
	if err != nil || !reflect.DeepEqual(got.CPUs, []int{5, 6}) {
		t.Fatalf("got %+v %v", got, err)
	}
	got, err = RecommendNuOSCPUs([]int{1, 2, 5, 6}, topo[:4], 2)
	if err != nil || !reflect.DeepEqual(got.CPUs, []int{1, 2}) {
		t.Fatalf("tie got %+v %v", got, err)
	}
}
