package factoryspec

import (
	"crypto/ed25519"
	"math"
	"testing"
)

func TestDeliveryStatement(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	scope := DeliveryStatementScope{TenantID: "tenant-a", CustomerID: "customer-a", ApplicationID: "app-a", OfferID: "application-rescue", Period: "2026-12", Currency: "USD", Exponent: 2, StatementID: "statement-v1"}
	statement := DeliveryStatement{Scope: scope, IssuerID: "issuer-a", Entries: []DeliveryEntry{
		{ID: "settled-a", Kind: "settled-revenue", MinorUnits: 10000},
		{ID: "refund-a", Kind: "refund", MinorUnits: 500},
		{ID: "labor-a", Kind: "labor", MinorUnits: 2000},
		{ID: "compute-a", Kind: "compute", MinorUnits: 200},
		{ID: "hosting-a", Kind: "hosting", MinorUnits: 100},
		{ID: "support-a", Kind: "support", MinorUnits: 0},
		{ID: "fees-a", Kind: "provider-fees", MinorUnits: 200},
	}}
	policy := DeliveryStatementPolicy{Scope: scope, IssuerID: "issuer-a", PublicKey: pub}
	sign := func(s DeliveryStatement) []byte {
		b, e := s.SigningBytes()
		if e != nil {
			t.Fatal(e)
		}
		return ed25519.Sign(priv, b)
	}
	sig := sign(statement)
	got, err := VerifyDeliveryStatement(statement, policy, sig)
	if err != nil || got.NetReceipts != 9500 || got.DirectCosts != 2500 || got.Contribution != 7000 {
		t.Fatalf("unexpected result %+v %v", got, err)
	}
	other := policy
	other.Scope.TenantID = "tenant-b"
	if _, err := VerifyDeliveryStatement(statement, other, sig); err == nil {
		t.Fatal("cross-tenant statement accepted")
	}
	other = policy
	other.Scope.StatementID = "statement-v2"
	if _, err := VerifyDeliveryStatement(statement, other, sig); err == nil {
		t.Fatal("stale statement accepted")
	}
	changed := statement
	changed.Entries = append([]DeliveryEntry(nil), statement.Entries...)
	changed.Entries[0].MinorUnits++
	if _, err := VerifyDeliveryStatement(changed, policy, sig); err == nil {
		t.Fatal("tampering accepted")
	}
	for _, tc := range []struct {
		name   string
		modify func(*DeliveryStatement)
	}{
		{"duplicate", func(s *DeliveryStatement) { s.Entries = append(s.Entries, s.Entries[0]) }},
		{"missing category", func(s *DeliveryStatement) { s.Entries = s.Entries[:6] }},
		{"negative", func(s *DeliveryStatement) { s.Entries[0].MinorUnits = -1 }},
		{"refund exceeds receipts", func(s *DeliveryStatement) { s.Entries[1].MinorUnits = 10001 }},
		{"overflow", func(s *DeliveryStatement) {
			s.Entries[0].MinorUnits = math.MaxInt64
			s.Entries = append(s.Entries, DeliveryEntry{ID: "settled-b", Kind: "settled-revenue", MinorUnits: 1})
		}},
		{"cost overflow", func(s *DeliveryStatement) { s.Entries[2].MinorUnits = math.MaxInt64 }},
		{"unsettled", func(s *DeliveryStatement) { s.Entries[0].Kind = "pending" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := statement
			s.Entries = append([]DeliveryEntry(nil), statement.Entries...)
			tc.modify(&s)
			raw, e := s.SigningBytes()
			if e != nil {
				return
			}
			if _, e := VerifyDeliveryStatement(s, policy, ed25519.Sign(priv, raw)); e == nil {
				t.Fatal("invalid statement accepted")
			}
		})
	}
}
