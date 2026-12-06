package repoprotocol

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

const (
	RegressionQualificationPurpose  = "regression-qualification-v1"
	RegressionQualificationArtifact = "regression-qualification-v1.json"
)

// RegressionQualificationScope identifies one server-admitted regression
// proposal and independently authored holdout. The expected scope comes from
// authenticated custody, never from the candidate or its advisory proposal.
type RegressionQualificationScope struct {
	Repository           string `json:"repository"`
	WorkItemID           string `json:"work_item_id"`
	Generation           int64  `json:"generation"`
	BaseSHA              string `json:"base_sha"`
	HeadSHA              string `json:"head_sha"`
	TreeSHA              string `json:"tree_sha"`
	ProposalSHA256       string `json:"proposal_sha256"`
	ScenarioSHA256       string `json:"scenario_sha256"`
	ImplementationAuthor string `json:"implementation_author"`
	ScenarioAuthor       string `json:"scenario_author"`
}

type RegressionQualificationStatement struct {
	Version      int                          `json:"version"`
	Scope        RegressionQualificationScope `json:"scope"`
	ReportSHA256 string                       `json:"report_sha256"`
}

type RegressionQualificationPolicy struct {
	CI     RemoteCIPolicy
	Scope  RegressionQualificationScope
	MaxAge time.Duration
}

// SignRegressionQualificationReceipt is a primitive for a privileged holdout
// attestor. Its key must not be available to implementation agents or generic
// CI signers. The attestor must independently establish actual checkout,
// scenario custody and execution before signing.
func SignRegressionQualificationReceipt(record RemoteCIRecord, keyID string, privateKey ed25519.PrivateKey) (RemoteCIReceipt, error) {
	return signRemoteCIReceipt(record, keyID, privateKey, RegressionQualificationPurpose)
}

// VerifyRegressionQualification authenticates evidence for one exact
// regression qualification. It does not schedule work, certify the issuer's
// isolation, establish authorship on its own, approve a merge or mutate state.
// The caller must supply the current trusted scope and distinct author
// identities from the authority that admitted the holdout.
func VerifyRegressionQualification(raw, report []byte, receipt RemoteCIReceipt, policy RegressionQualificationPolicy, now time.Time) error {
	p := policy.Scope
	if len(raw) == 0 || len(raw) > 65536 || len(report) == 0 || len(report) > 4<<20 {
		return errors.New("invalid regression evidence bounds")
	}
	if p.Generation <= 0 || p.Repository != policy.CI.Repository || policy.CI.Purpose != RegressionQualificationPurpose || receipt.Purpose != RegressionQualificationPurpose {
		return errors.New("invalid regression scope or issuer purpose")
	}
	for _, id := range []string{p.Repository, p.WorkItemID, p.ImplementationAuthor, p.ScenarioAuthor} {
		if !validateCIName(id) || len(id) > 512 {
			return errors.New("invalid regression identity")
		}
	}
	if p.ImplementationAuthor == p.ScenarioAuthor {
		return errors.New("holdout author must be independent")
	}
	for _, sha := range []string{p.BaseSHA, p.HeadSHA, p.TreeSHA} {
		if !validHexDigest(sha, 40) {
			return errors.New("invalid regression Git identity")
		}
	}
	if p.BaseSHA == p.HeadSHA || !validHexDigest(p.ProposalSHA256, 64) || !validHexDigest(p.ScenarioSHA256, 64) {
		return errors.New("invalid proposal or scenario commitment")
	}
	if err := receipt.Verify(p.HeadSHA, policy.CI); err != nil {
		return err
	}
	if policy.MaxAge <= 0 || now.IsZero() || now.Before(receipt.Record.FinishedAt) || now.Sub(receipt.Record.FinishedAt) > policy.MaxAge {
		return errors.New("regression evidence is stale or future-dated")
	}
	hash := sha256.Sum256(raw)
	matches := 0
	for _, a := range receipt.Record.Artifacts {
		if a.Name == RegressionQualificationArtifact && a.SizeBytes == int64(len(raw)) && a.SHA256 == hex.EncodeToString(hash[:]) {
			matches++
		}
	}
	if matches != 1 {
		return errors.New("signed regression statement artifact required")
	}
	var statement RegressionQualificationStatement
	if err := json.Unmarshal(raw, &statement); err != nil {
		return err
	}
	canonical, err := json.Marshal(statement)
	if err != nil || !bytes.Equal(canonical, raw) {
		return errors.New("noncanonical regression statement")
	}
	if statement.Version != 1 || statement.Scope != p {
		return errors.New("regression statement scope mismatch")
	}
	reportHash := sha256.Sum256(report)
	if statement.ReportSHA256 != hex.EncodeToString(reportHash[:]) {
		return errors.New("regression report digest mismatch")
	}
	return nil
}
