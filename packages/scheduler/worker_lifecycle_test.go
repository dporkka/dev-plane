package scheduler

import (
	"testing"
	"time"
)

func testWorkerObservation(now time.Time) WorkerObservation {
	return WorkerObservation{WorkerID: "gertrude", Generation: 4, ObservedAt: now, PrimaryFreeMiB: 61440, FastFreeMiB: 61440, InventoryComplete: true}
}

func TestWorkerAdmissionLifecycle(t *testing.T) {
	now := time.Unix(1800000000, 0)
	policy := WorkerStoragePolicy{PrimaryFloorMiB: 20480, FastFloorMiB: 35840, MaxAge: time.Minute}
	ready := WorkerLifecycle{WorkerID: "gertrude", Mode: WorkerReady, Generation: 4}
	obs := testWorkerObservation(now)
	if err := ready.Admit(obs, policy, now, 1024, 1024); err != nil {
		t.Fatal(err)
	}
	draining, err := ready.Transition(WorkerDraining, obs, policy, now)
	if err != nil || draining.Generation != 5 {
		t.Fatalf("drain: %+v %v", draining, err)
	}
	if err := draining.Admit(obs, policy, now, 0, 0); err == nil {
		t.Fatal("draining admitted new work")
	}
	obs.Generation = 5
	obs.Active = 1
	if _, err := draining.Transition(WorkerMaintenance, obs, policy, now); err == nil {
		t.Fatal("maintenance while active")
	}
	obs.Active = 0
	obs.Untracked = 1
	if _, err := draining.Transition(WorkerMaintenance, obs, policy, now); err == nil {
		t.Fatal("maintenance with untracked work")
	}
	obs.Untracked = 0
	maintenance, err := draining.Transition(WorkerMaintenance, obs, policy, now)
	if err != nil {
		t.Fatal(err)
	}
	obs.Generation = maintenance.Generation
	if _, err := maintenance.Transition(WorkerReady, obs, policy, now); err == nil {
		t.Fatal("direct reopen")
	}
	if _, err := maintenance.Transition(WorkerRecovering, obs, policy, now); err == nil {
		t.Fatal("missing maintenance receipt")
	}
	obs.MaintenanceComplete = true
	recovering, err := maintenance.Transition(WorkerRecovering, obs, policy, now)
	if err != nil {
		t.Fatal(err)
	}
	obs.Generation = recovering.Generation
	obs.FastFreeMiB = 35000
	if _, err := recovering.Transition(WorkerReady, obs, policy, now); err == nil {
		t.Fatal("reopen below floor")
	}
	obs.FastFreeMiB = 61440
	reopened, err := recovering.Transition(WorkerReady, obs, policy, now)
	if err != nil || reopened.Generation != 8 {
		t.Fatalf("reopen: %+v %v", reopened, err)
	}
	if err := reopened.Admit(obs, policy, now, 0, 0); err == nil {
		t.Fatal("stale generation accepted")
	}
}

func TestWorkerAdmissionRejectsInvalidObservations(t *testing.T) {
	now := time.Unix(1800000000, 0)
	p := WorkerStoragePolicy{PrimaryFloorMiB: 20480, FastFloorMiB: 35840, MaxAge: time.Minute}
	w := WorkerLifecycle{WorkerID: "gertrude", Mode: WorkerReady, Generation: 4}
	cases := map[string]func(*WorkerObservation){
		"wrong worker":           func(o *WorkerObservation) { o.WorkerID = "other" },
		"stale epoch":            func(o *WorkerObservation) { o.Generation-- },
		"old telemetry":          func(o *WorkerObservation) { o.ObservedAt = now.Add(-2 * time.Minute) },
		"future telemetry":       func(o *WorkerObservation) { o.ObservedAt = now.Add(time.Second) },
		"incomplete inventory":   func(o *WorkerObservation) { o.InventoryComplete = false },
		"untracked workload":     func(o *WorkerObservation) { o.Untracked = 1 },
		"negative active count":  func(o *WorkerObservation) { o.Active = -1 },
		"negative free capacity": func(o *WorkerObservation) { o.PrimaryFreeMiB = -1 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			o := testWorkerObservation(now)
			mutate(&o)
			if err := w.Admit(o, p, now, 0, 0); err == nil {
				t.Fatal("unsafe admission")
			}
		})
	}
	o := testWorkerObservation(now)
	if err := w.Admit(o, p, now, 40961, 0); err == nil {
		t.Fatal("projected primary floor violated")
	}
	if err := w.Admit(o, p, now, 0, 25601); err == nil {
		t.Fatal("projected fast floor violated")
	}
	if err := w.Admit(o, p, now, -1, 0); err == nil {
		t.Fatal("negative reservation")
	}
	if err := w.Admit(o, WorkerStoragePolicy{}, now, 0, 0); err == nil {
		t.Fatal("invalid policy")
	}
}

func TestWorkerDrainDoesNotDependOnHealthyStorage(t *testing.T) {
	now := time.Unix(1800000000, 0)
	w := WorkerLifecycle{WorkerID: "gertrude", Mode: WorkerReady, Generation: 4}
	p := WorkerStoragePolicy{PrimaryFloorMiB: 20480, FastFloorMiB: 35840, MaxAge: time.Minute}
	obs := testWorkerObservation(now)
	obs.PrimaryFreeMiB = 0
	obs.FastFreeMiB = 0
	obs.Active = 3
	d, err := w.Transition(WorkerDraining, obs, p, now)
	if err != nil || d.Mode != WorkerDraining {
		t.Fatalf("cannot drain under pressure: %v", err)
	}
}
