package repoprotocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

const factoryLandingArtifact = "factory-landing-v1.json"

type FactoryLandingScope struct {
	OrganizationID string `json:"organization_id"`
	PreparationID  string `json:"preparation_id"`
	WorkItemID     string `json:"work_item_id"`
	Repository     string `json:"repository"`
	PreviewSHA256  string `json:"preview_sha256"`
	BaseSHA        string `json:"base_sha"`
	HeadSHA        string `json:"head_sha"`
	Generation     int64  `json:"generation"`
}

type FactoryLandingStatement struct {
	Version  int                 `json:"version"`
	Scope    FactoryLandingScope `json:"scope"`
	Evidence EvidenceBundle      `json:"evidence"`
}

// VerifyFactoryLanding authenticates exact statement bytes using the existing
// signed CI artifact commitment and current attempt policy. The trusted issuer
// must separately establish actual source ancestry, landing and independent
// human approvals before signing; an ordinary green test job is not a landing
// issuer. Expected scope, gate set and both policies must be supplied by the
// server, never inferred from the statement or receipt. This pure verifier
// does not confer mutation authority or perform a durable completion.
func VerifyFactoryLanding(raw []byte, receipt RemoteCIReceipt, expected FactoryLandingScope, gates []string, landingPolicy RemoteCIPolicy, gatePolicies map[string]RemoteCIPolicy) error {
	return verifyFactoryLanding(raw, receipt, expected, gates, landingPolicy, gatePolicies, nil)
}

// VerifyFactoryLandingWithRegression requires independently resolved current
// regression custody in addition to the original exact landing policy. It is
// a pure verification boundary, not a live merge or issuer enrollment.
func VerifyFactoryLandingWithRegression(raw []byte, receipt RemoteCIReceipt, expected FactoryLandingScope, gates []string, landingPolicy RemoteCIPolicy, gatePolicies map[string]RemoteCIPolicy, regression RegressionGateInput) error {
	scope := regression.Policy.Scope
	if scope.Repository != expected.Repository || scope.WorkItemID != expected.WorkItemID || scope.BaseSHA != expected.BaseSHA || scope.HeadSHA != expected.HeadSHA || scope.Generation != expected.Generation {
		return errors.New("regression qualification landing scope mismatch")
	}
	return verifyFactoryLanding(raw, receipt, expected, gates, landingPolicy, gatePolicies, &regression)
}

func verifyFactoryLanding(raw []byte, receipt RemoteCIReceipt, expected FactoryLandingScope, gates []string, landingPolicy RemoteCIPolicy, gatePolicies map[string]RemoteCIPolicy, regression *RegressionGateInput) error {
	if len(raw) == 0 || len(raw) > 1<<20 || len(gates) == 0 || len(gates) > 256 || expected.Generation <= 0 || !validHexDigest(expected.PreviewSHA256, 64) || !validHexDigest(expected.BaseSHA, 40) || !validHexDigest(expected.HeadSHA, 40) {
		return errors.New("invalid factory landing scope or bounds")
	}
	for _, id := range []string{expected.OrganizationID, expected.PreparationID, expected.WorkItemID, expected.Repository} {
		if !validateCIName(id) || len(id) > 512 {
			return errors.New("invalid factory landing identity")
		}
	}
	if landingPolicy.Purpose != "" || landingPolicy.Repository != expected.Repository {
		return errors.New("factory landing issuer scope mismatch")
	}
	if err := receipt.Verify(expected.HeadSHA, landingPolicy); err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	matches := 0
	for _, artifact := range receipt.Record.Artifacts {
		if artifact.Name == factoryLandingArtifact {
			if artifact.SHA256 != digest || artifact.SizeBytes != int64(len(raw)) {
				return errors.New("factory landing artifact mismatch")
			}
			matches++
		}
	}
	if matches != 1 {
		return errors.New("exactly one signed factory landing artifact required")
	}
	var s FactoryLandingStatement
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	canonical, err := json.Marshal(s)
	if err != nil || !bytes.Equal(canonical, raw) {
		return errors.New("noncanonical factory landing statement")
	}
	if s.Version != 1 || s.Scope != expected || s.Evidence.WorkItemID != expected.WorkItemID || s.Evidence.BaseSHA != expected.BaseSHA || s.Evidence.HeadSHA != expected.HeadSHA {
		return errors.New("factory landing scope mismatch")
	}
	required := make(map[string]bool, len(gates))
	for _, name := range gates {
		if !validateCIName(name) || required[name] {
			return errors.New("invalid required gate set")
		}
		required[name] = true
	}
	if !required[GateHumanApproval] || !required[GateIndependentReview] || len(required) != len(s.Evidence.Gates) {
		return errors.New("incomplete factory landing gate set")
	}
	for _, gate := range s.Evidence.Gates {
		if !required[gate.Name] {
			return errors.New("unexpected factory landing gate")
		}
		if gate.RemoteCI != nil && gate.Name != GateRegressionQualification && gatePolicies[gate.Name].Repository != expected.Repository {
			return errors.New("factory remote gate repository mismatch")
		}
	}
	return s.Evidence.validateHead(expected.HeadSHA, gatePolicies, regression)
}
