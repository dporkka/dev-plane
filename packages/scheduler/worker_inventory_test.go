package scheduler

import (
	"testing"
	"time"
)

func inventoryFixture(now time.Time) (NLCBuildInventory, WorkerInventoryBinding, WorkerInventoryEvidence) {
	return NLCBuildInventory{SchemaVersion: 1, NodeID: "gertrude", Sequence: 10, ObservedAtMS: now.UnixMilli(), Healthy: true, Traits: []string{"workload.build-only"}, Storage: &WorkerVolumeReport{Generation: 7, Primary: WorkerVolume{UUID: "root-volume", FreeMiB: 40960}, Fast: WorkerVolume{UUID: "fast-volume", FreeMiB: 51200}}},
		WorkerInventoryBinding{NodeID: "gertrude", Generation: 7, PrimaryUUID: "root-volume", FastUUID: "fast-volume", LastObservedAtMS: now.Add(-time.Second).UnixMilli(), LastSequence: 9},
		WorkerInventoryEvidence{NodeID: "gertrude", Generation: 7, ObservedAt: now, Complete: true, Active: 1}
}

func TestNLCWorkerInventoryBinding(t *testing.T) {
	now := time.Unix(1800000000, 0)
	report, binding, evidence := inventoryFixture(now)
	o, err := WorkerObservationFromNLC("gertrude", "nlc.placement.inventory.gertrude", report, binding, evidence, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if o.PrimaryFreeMiB != 40960 || o.FastFreeMiB != 51200 || o.Active != 1 || o.Generation != 7 || !o.InventoryComplete || o.MaintenanceComplete {
		t.Fatalf("incorrect observation: %+v", o)
	}
}

func TestNLCWorkerInventoryRejectsUnsafeReports(t *testing.T) {
	now := time.Unix(1800000000, 0)
	cases := map[string]func(*NLCBuildInventory, *WorkerInventoryBinding, *WorkerInventoryEvidence){
		"no dual volume report": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) { r.Storage = nil },
		"wrong payload node":    func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) { r.NodeID = "other" },
		"unhealthy":             func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) { r.Healthy = false },
		"runtime eligible": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) {
			r.Traits = append(r.Traits, "runtime.http")
		},
		"runtime endpoint": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) {
			r.RuntimeEndpoint = "https://other"
		},
		"missing build-only": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) { r.Traits = nil },
		"wrong generation": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) {
			r.Storage.Generation--
		},
		"wrong volume": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) {
			r.Storage.Fast.UUID = "other"
		},
		"same physical volume": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) {
			r.Storage.Fast.UUID = r.Storage.Primary.UUID
			b.FastUUID = b.PrimaryUUID
		},
		"future sample": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) {
			r.ObservedAtMS = now.Add(time.Second).UnixMilli()
		},
		"expired sample": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) {
			r.ObservedAtMS = now.Add(-2 * time.Minute).UnixMilli()
		},
		"replayed cursor": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) {
			b.LastObservedAtMS = r.ObservedAtMS
			b.LastSequence = r.Sequence
		},
		"unknown workload ownership": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) { e.Untracked = 1 },
		"incomplete workload scan":   func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) { e.Complete = false },
		"wrong evidence generation":  func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) { e.Generation-- },
		"stale evidence": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) {
			e.ObservedAt = now.Add(-2 * time.Minute)
		},
		"negative workload count": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) { e.Active = -1 },
		"capacity overflow": func(r *NLCBuildInventory, b *WorkerInventoryBinding, e *WorkerInventoryEvidence) {
			r.Storage.Primary.FreeMiB = ^uint64(0)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			r, b, e := inventoryFixture(now)
			mutate(&r, &b, &e)
			if _, err := WorkerObservationFromNLC("gertrude", "nlc.placement.inventory.gertrude", r, b, e, now, time.Minute); err == nil {
				t.Fatal("unsafe report accepted")
			}
		})
	}
	r, b, e := inventoryFixture(now)
	if _, err := WorkerObservationFromNLC("other", "nlc.placement.inventory.gertrude", r, b, e, now, time.Minute); err == nil {
		t.Fatal("wrong authenticated principal")
	}
	if _, err := WorkerObservationFromNLC("gertrude", "nlc.placement.inventory.gertrude.extra", r, b, e, now, time.Minute); err == nil {
		t.Fatal("wrong inventory subject")
	}
}
