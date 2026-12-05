//go:build linux

package securityscan

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
)

const opaPolicyQuery = "data.devplane.security.allow"

func opaPolicyArgs() []string {
	return []string{"eval", "--strict-builtin-errors", "--format", "json", "--data", "/input/policy.rego", "--input", "/input/input.json", opaPolicyQuery}
}

// OPAPolicyPin is selected by a trusted controller, not the scanned project.
// The policy decision is evidence only; it is not scheduler authorization.
type OPAPolicyPin struct{ PolicySHA256, InputSHA256 string }
type OPAPolicyDecision struct {
	Allow          bool
	Execution      *IsolatedScannerResult
	DecisionSHA256 string
}

// ParseOPAPolicyDecision validates the pinned OPA single-expression response.
// Parsing alone establishes neither execution provenance nor authorization.
func ParseOPAPolicyDecision(raw []byte) (bool, error) {
	if err := validateOSVJSON(raw); err != nil {
		return false, err
	}
	root, err := osvObject(raw, "result")
	if err != nil {
		return false, err
	}
	rows, err := osvArray(root["result"])
	if err != nil || len(rows) != 1 {
		return false, errors.New("OPA decision missing or ambiguous")
	}
	row, err := osvObject(rows[0], "expressions")
	if err != nil {
		return false, err
	}
	expressions, err := osvArray(row["expressions"])
	if err != nil || len(expressions) != 1 {
		return false, errors.New("OPA expression missing or ambiguous")
	}
	exp, err := osvObject(expressions[0], "value", "text", "location")
	if err != nil {
		return false, err
	}
	loc, err := osvObject(exp["location"], "row", "col")
	if err != nil || string(loc["row"]) != "1" || string(loc["col"]) != "1" || osvString(exp["text"]) != opaPolicyQuery {
		return false, errors.New("OPA expression identity mismatch")
	}
	switch string(exp["value"]) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, errors.New("OPA verdict must be Boolean")
	}
}

// EvaluateOPAPolicy uses the existing fixed-argument, digest-pinned isolated
// scanner catalog. The trusted controller must authenticate the policy pin,
// input and execution catalog; a true result never substitutes for a live lease
// or independently authorized policy. No production catalog is populated here.
func (c *HostScannerCatalog) EvaluateOPAPolicy(ctx context.Context, pin OPAPolicyPin, policy, input []byte) (*OPAPolicyDecision, error) {
	if c == nil {
		return nil, errors.New("no host scanner catalog")
	}
	e, ok := c.entries["opa"]
	if !ok || !slices.Equal(e.Args, opaPolicyArgs()) {
		return nil, errors.New("OPA policy invocation not admitted")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(policy) == 0 || len(policy) > 1<<20 || len(input) == 0 || len(input) > 1<<20 || !validSHA256(pin.PolicySHA256) || !validSHA256(pin.InputSHA256) {
		return nil, errors.New("invalid OPA policy input bounds or pins")
	}
	policy = append([]byte(nil), policy...)
	input = append([]byte(nil), input...)
	ph, ih := sha256.Sum256(policy), sha256.Sum256(input)
	if hex.EncodeToString(ph[:]) != pin.PolicySHA256 || hex.EncodeToString(ih[:]) != pin.InputSHA256 {
		return nil, errors.New("OPA policy or input digest mismatch")
	}
	if err := validateOSVJSON(input); err != nil {
		return nil, err
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(input, &obj) != nil || obj == nil {
		return nil, errors.New("OPA policy input must be object")
	}
	files := []SnapshotFile{{Path: "policy.rego", Data: policy}, {Path: "input.json", Data: input}}
	snapshot, err := SnapshotSHA256(files)
	if err != nil {
		return nil, err
	}
	execution, err := c.Run(ctx, "opa", snapshot, files)
	if err != nil {
		return nil, err
	}
	allow, err := ParseOPAPolicyDecision(execution.Report)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	measured := sha256.Sum256([]byte("dev-plane/opa-policy-decision/v1\x00" + execution.PolicySHA256 + pin.PolicySHA256 + pin.InputSHA256))
	return &OPAPolicyDecision{Allow: allow, Execution: execution, DecisionSHA256: hex.EncodeToString(measured[:])}, nil
}
