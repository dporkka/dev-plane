package scheduler

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
)

// NLCBuildInventory mirrors the relevant schema-v1 NuLang Cloud inventory
// fields. DevPlaneStorage is additive; legacy aggregate disk reports cannot
// authorize a dual-volume worker.
type NLCBuildInventory struct {
	SchemaVersion   int                 `json:"schema_version"`
	NodeID          string              `json:"node_id"`
	Sequence        uint64              `json:"sequence"`
	ObservedAtMS    int64               `json:"observed_at_ms"`
	Healthy         bool                `json:"healthy"`
	Traits          []string            `json:"traits"`
	RuntimeEndpoint string              `json:"runtime_endpoint,omitempty"`
	Storage         *WorkerVolumeReport `json:"dev_plane_storage,omitempty"`
}

type WorkerVolumeReport struct {
	Generation uint64       `json:"generation"`
	Primary    WorkerVolume `json:"primary"`
	Fast       WorkerVolume `json:"fast"`
}
type WorkerVolume struct {
	UUID    string `json:"filesystem_uuid"`
	FreeMiB uint64 `json:"available_mib"`
}

// Binding comes from controller-owned enrollment and the last durably
// accepted inventory cursor, never from the report itself.
type WorkerInventoryBinding struct {
	NodeID                string
	Generation            uint64
	PrimaryUUID, FastUUID string
	LastObservedAtMS      int64
	LastSequence          uint64
}

// Evidence must originate from an independent workload reconciler, not the
// node's healthy bit or a caller-provided assertion from the inventory JSON.
type WorkerInventoryEvidence struct {
	NodeID              string
	Generation          uint64
	ObservedAt          time.Time
	Complete            bool
	Active, Untracked   int
	MaintenanceComplete bool
}

func validInventoryToken(id string) bool {
	return id != "" && !strings.ContainsAny(id, ".*>") && strings.IndexFunc(id, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) < 0
}
func freshWorkerSample(at, now time.Time, age time.Duration) bool {
	return age > 0 && !now.IsZero() && !at.IsZero() && !at.After(now) && now.Sub(at) <= age
}

// WorkerObservationFromNLC is a pure ingress adapter. The caller must
// authenticate the node principal, serialize cursor acceptance with the
// lifecycle state, and reconcile workloads independently before invoking it.
// This function does not publish, authorize dispatch, or mutate placement.
func WorkerObservationFromNLC(authenticatedNodeID, subject string, r NLCBuildInventory, b WorkerInventoryBinding, e WorkerInventoryEvidence, now time.Time, maxAge time.Duration) (WorkerObservation, error) {
	invalid := func(reason string) (WorkerObservation, error) {
		return WorkerObservation{}, fmt.Errorf("worker inventory rejected: %s", reason)
	}
	if !validInventoryToken(b.NodeID) || authenticatedNodeID != b.NodeID || r.NodeID != b.NodeID || subject != "nlc.placement.inventory."+b.NodeID {
		return invalid("node identity or subject")
	}
	if r.SchemaVersion != 1 || !r.Healthy || r.Sequence == 0 || r.ObservedAtMS <= 0 || !freshWorkerSample(time.UnixMilli(r.ObservedAtMS), now, maxAge) {
		return invalid("unhealthy, invalid or stale inventory")
	}
	if r.ObservedAtMS < b.LastObservedAtMS || (r.ObservedAtMS == b.LastObservedAtMS && r.Sequence <= b.LastSequence) {
		return invalid("non-increasing inventory cursor")
	}
	buildOnly := false
	for _, trait := range r.Traits {
		if trait == "workload.build-only" {
			buildOnly = true
		}
		if strings.HasPrefix(trait, "runtime.") || trait == "placement.disabled" {
			return invalid("incompatible placement trait")
		}
	}
	if !buildOnly || r.RuntimeEndpoint != "" {
		return invalid("not build-only")
	}
	if b.Generation == 0 || r.Storage == nil || r.Storage.Generation != b.Generation {
		return invalid("missing volume report or stale generation")
	}
	if b.PrimaryUUID == "" || b.FastUUID == "" || b.PrimaryUUID == b.FastUUID || r.Storage.Primary.UUID != b.PrimaryUUID || r.Storage.Fast.UUID != b.FastUUID {
		return invalid("filesystem enrollment mismatch")
	}
	if r.Storage.Primary.FreeMiB > math.MaxInt64 || r.Storage.Fast.FreeMiB > math.MaxInt64 {
		return invalid("capacity overflow")
	}
	if e.NodeID != b.NodeID || e.Generation != b.Generation || !e.Complete || e.Active < 0 || e.Untracked != 0 || !freshWorkerSample(e.ObservedAt, now, maxAge) {
		return invalid("workload evidence missing or unsafe")
	}
	observed := time.UnixMilli(r.ObservedAtMS)
	if e.ObservedAt.Before(observed) {
		observed = e.ObservedAt
	}
	return WorkerObservation{WorkerID: b.NodeID, Generation: b.Generation, ObservedAt: observed, PrimaryFreeMiB: int64(r.Storage.Primary.FreeMiB), FastFreeMiB: int64(r.Storage.Fast.FreeMiB), Active: e.Active, Untracked: e.Untracked, InventoryComplete: true, MaintenanceComplete: e.MaintenanceComplete}, nil
}
