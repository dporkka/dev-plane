package factoryspec

import (
	"math"
	"testing"
)

func deliveryFixture() DeliveryQuote {
	return DeliveryQuote{
		OfferID: "application-rescue", Revision: "v1", ScopeID: "scope-v1", TenantID: "tenant-a",
		Revenue: CommercialEstimate{CatalogVersion: "sales-v1", Currency: "USD", MinorUnits: 10000},
		CostCatalog: CommercialCatalog{Version: "cost-v1", Currency: "USD", Rates: []OperationRate{
			{ID: "labor", MinorUnits: 1000}, {ID: "compute", MinorUnits: 200}, {ID: "hosting", MinorUnits: 100}, {ID: "support", MinorUnits: 500}, {ID: "provider-fees", MinorUnits: 100},
		}},
		CostQuantities: []OperationQuantity{{ID: "labor", Quantity: 2}, {ID: "compute", Quantity: 3}, {ID: "hosting", Quantity: 1}, {ID: "support", Quantity: 1}, {ID: "provider-fees", Quantity: 1}},
	}
}

func TestDeliveryProposalEconomics(t *testing.T) {
	q := deliveryFixture()
	p, err := q.Draft()
	if err != nil || p.EstimatedCost.MinorUnits != 3300 || p.EstimatedGrossProfit != 6700 || p.TenantID != "tenant-a" || p.Revenue != q.Revenue || p.Status != "review-only" || len(p.AcceptanceCriteria) < 3 {
		t.Fatalf("unexpected proposal %+v %v", p, err)
	}
	q.Revenue.MinorUnits = 1000
	p, err = q.Draft()
	if err != nil || p.EstimatedGrossProfit != -2300 {
		t.Fatalf("loss must remain visible: %+v %v", p, err)
	}
}

func TestDeliveryProposalRejectsIncompleteOrAmbiguousInputs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*DeliveryQuote)
	}{
		{"unknown offer", func(q *DeliveryQuote) { q.OfferID = "other" }},
		{"empty tenant", func(q *DeliveryQuote) { q.TenantID = "" }},
		{"invalid scope", func(q *DeliveryQuote) { q.ScopeID = "../other" }},
		{"missing cost", func(q *DeliveryQuote) { q.CostQuantities = q.CostQuantities[:4] }},
		{"duplicate cost", func(q *DeliveryQuote) { q.CostQuantities[4] = q.CostQuantities[0] }},
		{"mixed currency", func(q *DeliveryQuote) { q.Revenue.Currency = "BRL" }},
		{"negative revenue", func(q *DeliveryQuote) { q.Revenue.MinorUnits = -1 }},
		{"overflow", func(q *DeliveryQuote) { q.CostQuantities[0].Quantity = math.MaxInt64 }},
		{"unexpected cost", func(q *DeliveryQuote) {
			q.CostCatalog.Rates = append(q.CostCatalog.Rates, OperationRate{ID: "other", MinorUnits: 1})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := deliveryFixture()
			tc.change(&q)
			if _, err := q.Draft(); err == nil {
				t.Fatal("invalid proposal accepted")
			}
		})
	}
}

func TestDeliveryOfferCriteriaAreIndependent(t *testing.T) {
	for _, id := range []string{"application-launch", "business-automation", "application-rescue", "managed-development", "white-label", "operator-pilot", "agency-audit"} {
		q := deliveryFixture()
		q.OfferID = id
		first, err := q.Draft()
		if err != nil || len(first.AcceptanceCriteria) < 3 {
			t.Fatalf("%s: %+v %v", id, first, err)
		}
		first.AcceptanceCriteria[0] = "changed"
		second, err := q.Draft()
		if err != nil || second.AcceptanceCriteria[0] == "changed" {
			t.Fatalf("%s: shared criteria", id)
		}
	}
}
