package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type TargetPlan struct {
	Plan                 Plan     `json:"plan"`
	Target               string   `json:"target"`
	MatrixSHA256         string   `json:"matrix_sha256"`
	Status               string   `json:"status"`
	RequiredEvidence     []string `json:"required_evidence"`
	DeploymentAuthorized bool     `json:"deployment_authorized"`
}

// Reject duplicate keys (including in ignored private metadata) before using
// any selected fields. Bounded depth protects this offline planning parser.
func checkMatrixJSON(d *json.Decoder, depth int) error {
	if depth > 32 {
		return fmt.Errorf("matrix nesting exceeds limit")
	}
	t, e := d.Token()
	if e != nil {
		return e
	}
	switch t {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			key, e := d.Token()
			if e != nil {
				return e
			}
			k, ok := key.(string)
			if !ok || seen[k] {
				return fmt.Errorf("duplicate or invalid matrix key")
			}
			seen[k] = true
			if e = checkMatrixJSON(d, depth+1); e != nil {
				return e
			}
		}
		t, e = d.Token()
		if e != nil || t != json.Delim('}') {
			return fmt.Errorf("invalid matrix object")
		}
	case json.Delim('['):
		for d.More() {
			if e = checkMatrixJSON(d, depth+1); e != nil {
				return e
			}
		}
		t, e = d.Token()
		if e != nil || t != json.Delim(']') {
			return fmt.Errorf("invalid matrix array")
		}
	case json.Delim('}'), json.Delim(']'):
		return fmt.Errorf("unexpected delimiter")
	}
	return nil
}
func matrixString(m map[string]json.RawMessage, k string) string {
	var s string
	if json.Unmarshal(m[k], &s) != nil {
		return ""
	}
	return s
}
func explicitlyFalse(m map[string]json.RawMessage, k string) bool {
	return bytes.Equal(bytes.TrimSpace(m[k]), []byte("false"))
}
func planTarget(manifest, matrix io.Reader, pin, target string) (TargetPlan, error) {
	var result TargetPlan
	raw, e := io.ReadAll(io.LimitReader(matrix, maxManifestBytes+1))
	if e != nil {
		return result, e
	}
	if len(raw) > maxManifestBytes || !sourceSHA256.MatchString(pin) || digest(raw) != pin {
		return result, fmt.Errorf("matrix size or pinned digest mismatch")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if e = checkMatrixJSON(d, 0); e != nil {
		return result, e
	}
	if _, e = d.Token(); e != io.EOF {
		return result, fmt.Errorf("trailing matrix data")
	}
	var m map[string]json.RawMessage
	if e = json.Unmarshal(raw, &m); e != nil {
		return result, e
	}
	if matrixString(m, "version") != "factory.compatibility.v1" || matrixString(m, "qualification") != "source-pinned-only" || !explicitlyFalse(m, "production_authorized") {
		return result, fmt.Errorf("matrix is not an unauthorized source-pinned candidate")
	}
	var targets map[string]map[string]json.RawMessage
	if e = json.Unmarshal(m["targets"], &targets); e != nil || len(targets) == 0 || len(targets) > 64 {
		return result, fmt.Errorf("invalid matrix targets")
	}
	for k, t := range targets {
		if !slug.MatchString(k) || !explicitlyFalse(t, "deployment_authorized") {
			return result, fmt.Errorf("invalid or enabled matrix target")
		}
		if s := matrixString(t, "status"); s != "candidate" && s != "unsupported" {
			return result, fmt.Errorf("invalid target status")
		}
		var required []string
		if e = json.Unmarshal(t["required_evidence"], &required); e != nil || len(required) == 0 || len(required) > 64 {
			return result, fmt.Errorf("invalid required evidence")
		}
		seen := map[string]bool{}
		for _, item := range required {
			if !slug.MatchString(item) || seen[item] {
				return result, fmt.Errorf("invalid evidence identity")
			}
			seen[item] = true
		}
	}
	t, ok := targets[target]
	if !ok || matrixString(t, "status") != "candidate" {
		return result, fmt.Errorf("target unavailable")
	}
	p, e := plan(manifest)
	if e != nil {
		return result, e
	}
	var backend, deployment string
	for _, s := range p.Steps {
		switch s.ID {
		case "backend":
			backend = s.Provider
		case "deployment-plan":
			deployment = s.Provider
		}
	}
	switch target {
	case "cloud-workspace":
		if deployment != "nulang-cloud" {
			return result, fmt.Errorf("workspace target requires cloud deployment plan")
		}
	case "reference-bytecode", "portable-wasm", "native-aot":
		if backend != "nulang" {
			return result, fmt.Errorf("compiler target requires Nulang backend")
		}
		if target == "portable-wasm" {
			for _, s := range p.Steps {
				if strings.EqualFold(s.ID, "workflow") {
					return result, fmt.Errorf("workflow requires separate backend qualification")
				}
			}
		}
	default:
		return result, fmt.Errorf("target selection not implemented")
	}
	var required []string
	if e = json.Unmarshal(t["required_evidence"], &required); e != nil {
		return result, e
	}
	return TargetPlan{Plan: p, Target: target, MatrixSHA256: pin, Status: "candidate", RequiredEvidence: required, DeploymentAuthorized: false}, nil
}
