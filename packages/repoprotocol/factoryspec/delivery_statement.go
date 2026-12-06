package factoryspec

import (
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

// DeliveryStatementScope must be pinned by the trusted caller, not inferred
// from the submitted receipt. Labels are not authenticated identities.
type DeliveryStatementScope struct {
	TenantID      string `json:"tenant_id"`
	CustomerID    string `json:"customer_id"`
	ApplicationID string `json:"application_id"`
	OfferID       string `json:"offer_id"`
	Period        string `json:"period"`
	Currency      string `json:"currency"`
	Exponent      uint8  `json:"exponent"`
	StatementID   string `json:"statement_id"`
}

type DeliveryEntry struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	MinorUnits int64  `json:"minor_units"`
}

// DeliveryStatement is an issuer-attested, period-scoped observation. It is
// not a payment command, recognized revenue ledger or proof of completeness.
type DeliveryStatement struct {
	Scope    DeliveryStatementScope `json:"scope"`
	IssuerID string                 `json:"issuer_id"`
	Entries  []DeliveryEntry        `json:"entries"`
}

type DeliveryStatementPolicy struct {
	Scope     DeliveryStatementScope
	IssuerID  string
	PublicKey ed25519.PublicKey
}

type DeliveryStatementSummary struct {
	Scope        DeliveryStatementScope `json:"scope"`
	NetReceipts  int64                  `json:"net_receipts_minor_units"`
	DirectCosts  int64                  `json:"direct_costs_minor_units"`
	Contribution int64                  `json:"contribution_minor_units"`
	Status       string                 `json:"status"`
}

func (s DeliveryStatement) SigningBytes() ([]byte, error) {
	if _, err := s.summarize(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return append([]byte("dev-plane/delivery-statement/v1\x00"), raw...), nil
}

func (s DeliveryStatement) summarize() (DeliveryStatementSummary, error) {
	var zero DeliveryStatementSummary
	for _, id := range []string{s.Scope.TenantID, s.Scope.CustomerID, s.Scope.ApplicationID, s.Scope.StatementID, s.IssuerID} {
		if len(id) > 128 || !slug.MatchString(id) {
			return zero, fmt.Errorf("invalid statement identity")
		}
	}
	if deliveryCriteria(s.Scope.OfferID) == nil {
		return zero, fmt.Errorf("unknown offer")
	}
	if _, err := time.Parse("2006-01", s.Scope.Period); err != nil {
		return zero, fmt.Errorf("invalid statement period")
	}
	if len(s.Scope.Currency) != 3 || s.Scope.Exponent > 4 {
		return zero, fmt.Errorf("invalid currency metadata")
	}
	for _, b := range []byte(s.Scope.Currency) {
		if b < 'A' || b > 'Z' {
			return zero, fmt.Errorf("invalid currency syntax")
		}
	}
	if len(s.Entries) == 0 || len(s.Entries) > 4096 {
		return zero, fmt.Errorf("invalid entry count")
	}
	seen := map[string]bool{}
	required := map[string]bool{"labor": false, "compute": false, "hosting": false, "support": false, "provider-fees": false, "settled-revenue": false, "refund": false}
	var revenue, refund, cost int64
	for _, e := range s.Entries {
		if len(e.ID) > 128 || !slug.MatchString(e.ID) || seen[e.ID] || e.MinorUnits < 0 {
			return zero, fmt.Errorf("invalid or duplicate entry")
		}
		if _, ok := required[e.Kind]; !ok {
			return zero, fmt.Errorf("unknown entry kind")
		}
		seen[e.ID] = true
		required[e.Kind] = true
		target := &cost
		switch e.Kind {
		case "settled-revenue":
			target = &revenue
		case "refund":
			target = &refund
		}
		if e.MinorUnits > math.MaxInt64-*target {
			return zero, fmt.Errorf("statement overflow")
		}
		*target += e.MinorUnits
	}
	for _, present := range required {
		if !present {
			return zero, fmt.Errorf("missing statement category")
		}
	}
	if refund > revenue {
		return zero, fmt.Errorf("refund exceeds scoped receipts; requires separate reconciliation")
	}
	net := revenue - refund
	return DeliveryStatementSummary{Scope: s.Scope, NetReceipts: net, DirectCosts: cost, Contribution: net - cost, Status: "verified-observation-only"}, nil
}

// VerifyDeliveryStatement verifies an exact scope and pinned issuer. The
// caller must resolve issuer authority, currency exponent, entry provenance,
// revocation and the current statement identity from independent trusted
// storage. This function does not persist replay fences or establish that
// all upstream transactions were included. Never use it as posting authority.
func VerifyDeliveryStatement(s DeliveryStatement, p DeliveryStatementPolicy, sig []byte) (DeliveryStatementSummary, error) {
	var zero DeliveryStatementSummary
	if s.Scope != p.Scope || s.IssuerID != p.IssuerID || len(p.PublicKey) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize {
		return zero, fmt.Errorf("statement policy mismatch")
	}
	raw, err := s.SigningBytes()
	if err != nil {
		return zero, err
	}
	if !ed25519.Verify(p.PublicKey, raw, sig) {
		return zero, fmt.Errorf("invalid statement signature")
	}
	return s.summarize()
}
