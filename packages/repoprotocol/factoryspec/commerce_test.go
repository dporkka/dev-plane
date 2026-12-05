package factoryspec

import (
	"math"
	"testing"
)

func TestCommercialEstimate(t *testing.T) {
	catalog := CommercialCatalog{Version: "v1", Currency: "USD", Rates: []OperationRate{{ID: "basic", MinorUnits: 25}, {ID: "standard", MinorUnits: 50}}}
	estimate, err := catalog.Estimate([]OperationQuantity{{ID: "basic", Quantity: 2}, {ID: "standard", Quantity: 3}})
	if err != nil || estimate.MinorUnits != 200 || estimate.Currency != "USD" || estimate.CatalogVersion != "v1" {
		t.Fatalf("unexpected quote: %+v %v", estimate, err)
	}
	cases := []struct {
		name       string
		quantities []OperationQuantity
	}{
		{"unknown", []OperationQuantity{{ID: "other", Quantity: 1}}},
		{"negative", []OperationQuantity{{ID: "basic", Quantity: -1}}},
		{"duplicate", []OperationQuantity{{ID: "basic", Quantity: 1}, {ID: "basic", Quantity: 1}}},
		{"overflow", []OperationQuantity{{ID: "basic", Quantity: math.MaxInt64}}},
		{"empty", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := catalog.Estimate(tc.quantities); err == nil {
				t.Fatal("invalid estimate accepted")
			}
		})
	}
	catalog.Rates = append(catalog.Rates, OperationRate{ID: "basic", MinorUnits: 1})
	if _, err := catalog.Estimate([]OperationQuantity{{ID: "basic", Quantity: 1}}); err == nil {
		t.Fatal("ambiguous tariff accepted")
	}
}

func TestCommissionEstimate(t *testing.T) {
	cases := []struct {
		name           string
		net, bps, want int64
		invalid        bool
	}{
		{"percentage", 999, 2000, 199, false},
		{"zero", 0, 2000, 0, false},
		{"full", math.MaxInt64, 10000, math.MaxInt64, false},
		{"negative", -1, 2000, 0, true},
		{"over100", 100, 10001, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := EstimateCommission(tc.net, tc.bps)
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatalf("got %d %v", got, err)
			}
		})
	}
}
