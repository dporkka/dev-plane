package scheduler

import (
	"fmt"
	"time"
)

type WorkerMode string

const (
	WorkerReady       WorkerMode = "ready"
	WorkerDraining    WorkerMode = "draining"
	WorkerMaintenance WorkerMode = "maintenance"
	WorkerRecovering  WorkerMode = "recovering"
)

// WorkerLifecycle is a pure policy snapshot, not a durable lock or scheduler.
// Callers must compare-and-swap Generation with admission/dispatch in one
// authoritative transaction, and retain existing claims until completion.
type WorkerLifecycle struct {
	WorkerID   string
	Mode       WorkerMode
	Generation uint64
}

// WorkerObservation must come from an authenticated inventory/receipt source.
// Active includes reservations, queued dispatches, and running workloads.
// Untracked counts work outside the authoritative inventory.
type WorkerObservation struct {
	WorkerID                    string
	Generation                  uint64
	ObservedAt                  time.Time
	PrimaryFreeMiB, FastFreeMiB int64
	Active, Untracked           int
	InventoryComplete           bool
	MaintenanceComplete         bool
}

type WorkerStoragePolicy struct {
	PrimaryFloorMiB, FastFloorMiB int64
	MaxAge                        time.Duration
}

func (w WorkerLifecycle) identity(o WorkerObservation) error {
	if w.WorkerID == "" || w.Generation == 0 || o.WorkerID != w.WorkerID || o.Generation != w.Generation {
		return fmt.Errorf("worker identity or generation mismatch")
	}
	return nil
}

func (w WorkerLifecycle) validate(o WorkerObservation, p WorkerStoragePolicy, now time.Time) error {
	if err := w.identity(o); err != nil {
		return err
	}
	if p.PrimaryFloorMiB <= 0 || p.FastFloorMiB <= 0 || p.MaxAge <= 0 {
		return fmt.Errorf("invalid storage policy")
	}
	if now.IsZero() || o.ObservedAt.IsZero() || o.ObservedAt.After(now) || now.Sub(o.ObservedAt) > p.MaxAge {
		return fmt.Errorf("stale or invalid worker observation")
	}
	if !o.InventoryComplete || o.Active < 0 || o.Untracked != 0 || o.PrimaryFreeMiB < 0 || o.FastFreeMiB < 0 {
		return fmt.Errorf("incomplete or invalid worker inventory")
	}
	return nil
}

func (w WorkerLifecycle) Admit(o WorkerObservation, p WorkerStoragePolicy, now time.Time, primaryReserveMiB, fastReserveMiB int64) error {
	if w.Mode != WorkerReady {
		return fmt.Errorf("worker not ready: %s", w.Mode)
	}
	if err := w.validate(o, p, now); err != nil {
		return err
	}
	if primaryReserveMiB < 0 || fastReserveMiB < 0 || primaryReserveMiB > o.PrimaryFreeMiB || fastReserveMiB > o.FastFreeMiB {
		return fmt.Errorf("invalid storage reservation")
	}
	if o.PrimaryFreeMiB-primaryReserveMiB < p.PrimaryFloorMiB || o.FastFreeMiB-fastReserveMiB < p.FastFloorMiB {
		return fmt.Errorf("projected storage floor violated")
	}
	return nil
}

// Transition never cancels work. Draining is permitted even under pressure;
// maintenance requires complete, fresh evidence of zero outstanding work.
func (w WorkerLifecycle) Transition(next WorkerMode, o WorkerObservation, p WorkerStoragePolicy, now time.Time) (WorkerLifecycle, error) {
	if err := w.identity(o); err != nil {
		return w, err
	}
	if w.Generation == ^uint64(0) {
		return w, fmt.Errorf("worker generation exhausted")
	}
	switch {
	case w.Mode == WorkerReady && next == WorkerDraining:
		// A drain is safe even when telemetry is stale or capacity is exhausted.
	case w.Mode == WorkerDraining && next == WorkerMaintenance:
		if err := w.validate(o, p, now); err != nil {
			return w, err
		}
		if o.Active != 0 {
			return w, fmt.Errorf("outstanding workload claims")
		}
	case w.Mode == WorkerMaintenance && next == WorkerRecovering:
		if err := w.validate(o, p, now); err != nil {
			return w, err
		}
		if o.Active != 0 || !o.MaintenanceComplete {
			return w, fmt.Errorf("maintenance completion not established")
		}
	case w.Mode == WorkerRecovering && next == WorkerReady:
		if o.Active != 0 {
			return w, fmt.Errorf("outstanding workload claims")
		}
		candidate := w
		candidate.Mode = WorkerReady
		if err := candidate.Admit(o, p, now, 0, 0); err != nil {
			return w, err
		}
	default:
		return w, fmt.Errorf("invalid worker transition: %s -> %s", w.Mode, next)
	}
	w.Mode = next
	w.Generation++
	return w, nil
}
