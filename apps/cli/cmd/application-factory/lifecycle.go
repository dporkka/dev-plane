package main

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
)

// LifecycleReport compares desired plans only. It is not an inventory of a
// deployed application, a migration plan, or authorization to make changes.
type LifecycleReport struct {
	Version            int      `json:"version"`
	Mode               string   `json:"mode"`
	Name               string   `json:"name"`
	BaselinePlanSHA256 string   `json:"baseline_plan_sha256"`
	DesiredPlanSHA256  string   `json:"desired_plan_sha256"`
	Added              []string `json:"added"`
	Removed            []string `json:"removed"`
	Changed            []string `json:"changed"`
	Requalify          []string `json:"requalify"`
}

func lifecycle(baseline, desired io.Reader) (LifecycleReport, error) {
	before, err := plan(baseline)
	if err != nil {
		return LifecycleReport{}, fmt.Errorf("baseline: %w", err)
	}
	after, err := plan(desired)
	if err != nil {
		return LifecycleReport{}, fmt.Errorf("desired: %w", err)
	}
	if before.Name != after.Name || before.Version != after.Version {
		return LifecycleReport{}, fmt.Errorf("baseline and desired must identify the same application and plan version")
	}
	oldJSON, err := json.Marshal(before)
	if err != nil {
		return LifecycleReport{}, err
	}
	newJSON, err := json.Marshal(after)
	if err != nil {
		return LifecycleReport{}, err
	}
	r := LifecycleReport{Version: 1, Mode: "advisory-only", Name: before.Name, BaselinePlanSHA256: digest(oldJSON), DesiredPlanSHA256: digest(newJSON), Added: []string{}, Removed: []string{}, Changed: []string{}, Requalify: []string{}}
	old := map[string]Step{}
	next := map[string]Step{}
	for _, s := range before.Steps {
		old[s.ID] = s
	}
	for _, s := range after.Steps {
		next[s.ID] = s
	}
	// Removals are reverse dependency order; additions and requalification
	// are forward dependency order. Neither list is executable.
	for i := len(before.Steps) - 1; i >= 0; i-- {
		id := before.Steps[i].ID
		if _, ok := next[id]; !ok {
			r.Removed = append(r.Removed, id)
		}
	}
	affected := map[string]bool{}
	for _, s := range after.Steps {
		prior, ok := old[s.ID]
		switch {
		case !ok:
			r.Added = append(r.Added, s.ID)
			affected[s.ID] = true
		case prior.Provider != s.Provider || !slices.Equal(prior.Requires, s.Requires):
			r.Changed = append(r.Changed, s.ID)
			affected[s.ID] = true
		}
		for _, dependency := range s.Requires {
			if affected[dependency] {
				affected[s.ID] = true
			}
		}
		if affected[s.ID] {
			r.Requalify = append(r.Requalify, s.ID)
		}
	}
	return r, nil
}
