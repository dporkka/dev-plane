package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
)

type ProviderChange struct {
	Step          string `json:"step"`
	BeforeVersion string `json:"before_version,omitempty"`
	AfterVersion  string `json:"after_version,omitempty"`
	BeforeSHA256  string `json:"before_sha256,omitempty"`
	AfterSHA256   string `json:"after_sha256,omitempty"`
}
type VerifiedLifecycleReport struct {
	Version            int              `json:"version"`
	Mode               string           `json:"mode"`
	Repository         string           `json:"repository"`
	BaselineHead       string           `json:"baseline_head"`
	BaselineTreeSHA256 string           `json:"baseline_tree_sha256"`
	DesiredTreeSHA256  string           `json:"desired_tree_sha256"`
	Plan               LifecycleReport  `json:"plan"`
	ProviderChanges    []ProviderChange `json:"provider_changes"`
}

func boundedManifest(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxManifestBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxManifestBytes {
		return nil, fmt.Errorf("manifest too large")
	}
	return b, nil
}
func providerIdentity(p provider) string {
	// provider contains only JSON-serializable scalars and template pins.
	b, _ := json.Marshal(p)
	return digest(b)
}

// This verifies the exact initial generated commit, not a deployed or
// subsequently edited application. No target is written or executed.
func verifiedLifecycle(ctx context.Context, baseline, desired, receipt io.Reader, dir, repoID, head string) (VerifiedLifecycleReport, error) {
	var result VerifiedLifecycleReport
	b, err := boundedManifest(baseline)
	if err != nil {
		return result, err
	}
	d, err := boundedManifest(desired)
	if err != nil {
		return result, err
	}
	report, err := lifecycle(bytes.NewReader(b), bytes.NewReader(d))
	if err != nil {
		return result, err
	}
	before, err := plan(bytes.NewReader(b))
	if err != nil {
		return result, err
	}
	after, err := plan(bytes.NewReader(d))
	if err != nil {
		return result, err
	}
	h, err := handoff(ctx, bytes.NewReader(b), receipt, dir, repoID, head)
	if err != nil {
		return result, err
	}
	old, _, err := renderPlan(before)
	if err != nil {
		return result, err
	}
	target, _, err := renderPlan(after)
	if err != nil {
		return result, err
	}
	result = VerifiedLifecycleReport{Version: 1, Mode: "initial-commit-advisory-only", Repository: repoID, BaselineHead: h.CandidateHead, BaselineTreeSHA256: h.TreeSHA256, DesiredTreeSHA256: target.TreeSHA256, Plan: report, ProviderChanges: []ProviderChange{}}
	prior := map[string]provider{}
	next := map[string]provider{}
	affected := map[string]bool{}
	for _, s := range report.Requalify {
		affected[s] = true
	}
	for _, p := range old.Providers {
		prior[p.Step] = p
	}
	for _, p := range target.Providers {
		next[p.Step] = p
		prev, ok := prior[p.Step]
		id := providerIdentity(p)
		if !ok || providerIdentity(prev) != id {
			change := ProviderChange{Step: p.Step, AfterVersion: p.Version, AfterSHA256: id}
			if ok {
				change.BeforeVersion = prev.Version
				change.BeforeSHA256 = providerIdentity(prev)
			}
			result.ProviderChanges = append(result.ProviderChanges, change)
			affected[p.Step] = true
		}
	}
	for i := len(old.Providers) - 1; i >= 0; i-- {
		p := old.Providers[i]
		if _, ok := next[p.Step]; !ok {
			result.ProviderChanges = append(result.ProviderChanges, ProviderChange{Step: p.Step, BeforeVersion: p.Version, BeforeSHA256: providerIdentity(p)})
		}
	}
	result.Plan.Requalify = []string{}
	for _, s := range after.Steps {
		for _, dep := range s.Requires {
			if affected[dep] {
				affected[s.ID] = true
			}
		}
		if affected[s.ID] {
			result.Plan.Requalify = append(result.Plan.Requalify, s.ID)
		}
	}
	return result, nil
}
