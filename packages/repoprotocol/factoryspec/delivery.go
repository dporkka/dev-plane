package factoryspec

import "fmt"

// DeliveryQuote is an untrusted, offline estimation input. The tenant ID is
// a label, never an authenticated identity. No price, scope or rate is approved.
type DeliveryQuote struct {
	OfferID        string              `json:"offer_id"`
	Revision       string              `json:"revision"`
	ScopeID        string              `json:"scope_id"`
	TenantID       string              `json:"tenant_id"`
	Revenue        CommercialEstimate  `json:"revenue"`
	CostCatalog    CommercialCatalog   `json:"cost_catalog"`
	CostQuantities []OperationQuantity `json:"cost_quantities"`
}

// DeliveryProposal is advisory only; it is not a sale, booking, invoice,
// contract, cost ledger, approval receipt or authorization to generate.
type DeliveryProposal struct {
	OfferID              string             `json:"offer_id"`
	Revision             string             `json:"revision"`
	ScopeID              string             `json:"scope_id"`
	TenantID             string             `json:"tenant_id"`
	Revenue              CommercialEstimate `json:"revenue"`
	EstimatedCost        CommercialEstimate `json:"estimated_cost"`
	EstimatedGrossProfit int64              `json:"estimated_gross_profit_minor_units"`
	AcceptanceCriteria   []string           `json:"acceptance_criteria"`
	Status               string             `json:"status"`
}

// Draft requires explicit quantities (including explicit zero) for every
// supported direct-cost category and a same-currency caller-supplied quote.
// It reuses the commercial estimate arithmetic; no data is persisted.
func (q DeliveryQuote) Draft() (DeliveryProposal, error) {
	var zero DeliveryProposal
	for _, id := range []string{q.Revision, q.ScopeID, q.TenantID, q.Revenue.CatalogVersion} {
		if !slug.MatchString(id) || len(id) > 128 {
			return zero, fmt.Errorf("invalid delivery identity")
		}
	}
	criteria := deliveryCriteria(q.OfferID)
	if criteria == nil {
		return zero, fmt.Errorf("unknown delivery offer")
	}
	if q.Revenue.MinorUnits < 0 || q.Revenue.Currency != q.CostCatalog.Currency {
		return zero, fmt.Errorf("invalid revenue or mixed currency")
	}
	required := map[string]bool{"labor": true, "compute": true, "hosting": true, "support": true, "provider-fees": true}
	if len(q.CostCatalog.Rates) != len(required) || len(q.CostQuantities) != len(required) {
		return zero, fmt.Errorf("incomplete direct-cost categories")
	}
	for _, rate := range q.CostCatalog.Rates {
		if !required[rate.ID] {
			return zero, fmt.Errorf("unknown direct-cost category")
		}
	}
	cost, err := q.CostCatalog.Estimate(q.CostQuantities)
	if err != nil {
		return zero, err
	}
	// Both amounts are nonnegative signed integers, so the difference cannot overflow.
	return DeliveryProposal{OfferID: q.OfferID, Revision: q.Revision, ScopeID: q.ScopeID, TenantID: q.TenantID, Revenue: q.Revenue, EstimatedCost: cost, EstimatedGrossProfit: q.Revenue.MinorUnits - cost.MinorUnits, AcceptanceCriteria: criteria, Status: "review-only"}, nil
}

// These are proposed evidence IDs, not completed or sufficient acceptance
// checks. Each customer scope must be separately reviewed and approved.
func deliveryCriteria(id string) []string {
	switch id {
	case "application-launch":
		return []string{"scope-approved", "tenant-isolation-tested", "browser-acceptance", "deployment-handoff"}
	case "business-automation":
		return []string{"scope-approved", "workflow-replay-tested", "integration-failure-tested", "operator-handoff"}
	case "application-rescue":
		return []string{"scope-approved", "baseline-reproduced", "regression-tests-pass", "security-findings-dispositioned", "rollback-proven"}
	case "managed-development":
		return []string{"scope-approved", "capacity-bounded", "change-acceptance", "support-handoff"}
	case "white-label":
		return []string{"scope-approved", "asset-license-reviewed", "tenant-isolation-tested", "domain-control-verified", "brand-revocation-tested"}
	case "operator-pilot":
		return []string{"scope-approved", "canonical-plan-verified", "sample-import-verified", "proposal-booking-verified", "payment-proof-reviewed"}
	case "agency-audit":
		return []string{"scope-approved", "canonical-plan-verified", "audit-findings-verified", "report-sharing-verified", "repeat-monitoring-verified"}
	default:
		return nil
	}
}
