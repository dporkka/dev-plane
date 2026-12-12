package scheduler

import (
	"math"
	"testing"
)

func extremeCapacityManifest() Manifest {
	return Manifest{MaxParallel: 4, Capacity: Capacity{CPU: 8, MemoryMB: math.MaxInt},
		Tasks: []Task{
			{ID: "a", Owns: []string{"a"}, Resources: Resources{CPU: 1, MemoryMB: math.MaxInt - 1}},
			{ID: "b", Owns: []string{"b"}, Resources: Resources{CPU: 1, MemoryMB: 2}},
			{ID: "c", Owns: []string{"c"}, Resources: Resources{CPU: 1, MemoryMB: 1}},
		}}
}

func TestNextRejectsCandidateMemorySumOverflow(t *testing.T) {
	d, err := Next(extremeCapacityManifest(), State{"a": StatusRunning})
	if err != nil || len(d.Ready) != 1 || d.Ready[0] != "c" {
		t.Fatalf("only exact-fit c is admissible: %+v, %v", d, err)
	}
}

func TestNextDoesNotAdmitWhenExistingRunningClaimsOverflow(t *testing.T) {
	d, err := Next(extremeCapacityManifest(), State{"a": StatusRunning, "b": StatusRunning})
	if err != nil || len(d.Ready) != 0 {
		t.Fatalf("overcommitted running claims must block new admission: %+v, %v", d, err)
	}
}

func TestValidateRejectsNonfiniteCPU(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		m := extremeCapacityManifest()
		m.Capacity.CPU = value
		if Validate(m) == nil {
			t.Errorf("accepted capacity CPU %v", value)
		}
		m = extremeCapacityManifest()
		m.Tasks[0].Resources.CPU = value
		if Validate(m) == nil {
			t.Errorf("accepted task CPU %v", value)
		}
	}
}
