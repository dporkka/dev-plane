package runtimes

import (
	"reflect"
	"testing"
)

func TestNuOSCgroupObservationUnits(t *testing.T) {
	a, e := ParseNuOSCgroupObservation("usage_usec 2345678\nuser_usec 2000000\nsystem_usec 345678\nnr_throttled 4\n", "4096\n", "8192\n", "3\n")
	if e != nil || a != (NuOSCgroupObservation{CPUUsageMicroseconds: 2345678, CPUThrottledPeriods: 4, MemoryCurrentBytes: 4096, MemoryPeakBytes: 8192, Tasks: 3}) {
		t.Fatalf("%+v %v", a, e)
	}
}
func TestNuOSCgroupObservationRejectsInvalid(t *testing.T) {
	for _, tc := range [][4]string{
		{"user_usec 2\n", "1", "2", "1"},
		{"usage_usec 1\nusage_usec 2\n", "1", "2", "1"},
		{"usage_usec -1\n", "1", "2", "1"},
		{"usage_usec 18446744073709551616\n", "1", "2", "1"},
		{"usage_usec 1\nnr_throttled 0\n", "max", "2", "1"},
		{"usage_usec 1\nnr_throttled 0\n", "3", "2", "1"},
		{"usage_usec 1\nnr_throttled 0\n", "1", "2", "-1"},
		{"usage_usec 1\nnr_throttled 0\n", "1", "2", "1 2"},
	} {
		a, e := ParseNuOSCgroupObservation(tc[0], tc[1], tc[2], tc[3])
		if e == nil || !reflect.DeepEqual(a, NuOSCgroupObservation{}) {
			t.Fatalf("accepted invalid %q: %+v %v", tc, a, e)
		}
	}
}
