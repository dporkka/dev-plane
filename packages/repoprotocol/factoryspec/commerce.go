package factoryspec

import (
	"fmt"
	"math"
)

// CommercialCatalog is an untrusted, caller-supplied advisory rate card. It is
// not a signed tariff, entitlement, provider catalog, or settlement authority.
type CommercialCatalog struct {
	Version  string          `json:"version"`
	Currency string          `json:"currency"`
	Rates    []OperationRate `json:"rates"`
}
type OperationRate struct {
	ID         string `json:"id"`
	MinorUnits int64  `json:"minor_units"`
}
type OperationQuantity struct {
	ID       string `json:"id"`
	Quantity int64  `json:"quantity"`
}
type CommercialEstimate struct {
	CatalogVersion string `json:"catalog_version"`
	Currency       string `json:"currency"`
	MinorUnits     int64  `json:"minor_units"`
}

// Estimate computes a nonbinding, single-currency quote in integer minor units.
// Currency syntax is checked, not supported-provider currency or exponent.
func (c CommercialCatalog) Estimate(quantities []OperationQuantity) (CommercialEstimate, error) {
	var zero CommercialEstimate
	if !slug.MatchString(c.Version) || len(c.Currency) != 3 || len(c.Rates) == 0 || len(c.Rates) > 256 || len(quantities) == 0 || len(quantities) > 256 {
		return zero, fmt.Errorf("invalid estimate catalog or quantity count")
	}
	for _, b := range []byte(c.Currency) {
		if b < 'A' || b > 'Z' {
			return zero, fmt.Errorf("invalid currency syntax")
		}
	}
	rates := make(map[string]int64, len(c.Rates))
	for _, rate := range c.Rates {
		if _, ok := rates[rate.ID]; ok || !slug.MatchString(rate.ID) || rate.MinorUnits < 0 {
			return zero, fmt.Errorf("invalid or duplicate rate")
		}
		rates[rate.ID] = rate.MinorUnits
	}
	seen := make(map[string]bool, len(quantities))
	var total int64
	for _, q := range quantities {
		rate, ok := rates[q.ID]
		if !ok || seen[q.ID] || q.Quantity < 0 {
			return zero, fmt.Errorf("invalid or duplicate quantity")
		}
		seen[q.ID] = true
		if rate != 0 && q.Quantity > (math.MaxInt64-total)/rate {
			return zero, fmt.Errorf("estimate overflow")
		}
		total += rate * q.Quantity
	}
	return CommercialEstimate{CatalogVersion: c.Version, Currency: c.Currency, MinorUnits: total}, nil
}

// EstimateCommission floors an advisory percentage of net minor units.
// The caller supplies the basis; this does not determine qualification,
// recognize payment, accrue a liability or authorize a payout.
func EstimateCommission(netMinorUnits, basisPoints int64) (int64, error) {
	if netMinorUnits < 0 || basisPoints < 0 || basisPoints > 10000 {
		return 0, fmt.Errorf("invalid commission inputs")
	}
	return (netMinorUnits/10000)*basisPoints + (netMinorUnits%10000)*basisPoints/10000, nil
}
