package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// The signed grant binds the exact policy bytes, not a mutable filename.
func signedFixture(t *testing.T, policySHA string, now time.Time) ([]byte, ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	grant := sourceGrant{Version: 1, Purpose: "private-source-read", PolicySHA256: policySHA, IssuedAt: now, ExpiresAt: now.Add(time.Minute)}
	return signFixture(t, grant, priv), pub, priv
}
func signFixture(t *testing.T, grant sourceGrant, priv ed25519.PrivateKey) []byte {
	t.Helper()
	raw, err := json.Marshal(grant)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, append([]byte(sourceGrantDomain), raw...))
	b, err := json.Marshal(signedSourceGrant{Grant: grant, Signature: hex.EncodeToString(sig)})
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestSourceGrantDeniesSubstitutionAndTimeViolations(t *testing.T) {
	p, _, _ := fixturePolicy()
	raw, _ := json.Marshal(p)
	pin := digest(raw)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	signed, pub, priv := signedFixture(t, pin, now)
	if _, err := verifySourceGrant(signed, pub, pin, now); err != nil {
		t.Fatal(err)
	}
	other, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		raw   []byte
		key   ed25519.PublicKey
		pin   string
		clock time.Time
	}{
		{"wrong authority", signed, other, pin, now},
		{"wrong policy", signed, pub, strings.Repeat("0", 64), now},
		{"expired", signed, pub, pin, now.Add(time.Minute)},
		{"future", signed, pub, pin, now.Add(-time.Second)},
		{"duplicate field", bytes.Replace(signed, []byte(`"version":1`), []byte(`"version":1,"version":1`), 1), pub, pin, now},
		{"wrong purpose", signFixture(t, sourceGrant{1, "deployment", pin, now, now.Add(time.Minute)}, priv), pub, pin, now},
		{"overlong lifetime", signFixture(t, sourceGrant{1, "private-source-read", pin, now, now.Add(16 * time.Minute)}, priv), pub, pin, now},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, e := verifySourceGrant(tc.raw, tc.key, tc.pin, tc.clock); e == nil {
				t.Fatal("invalid grant admitted")
			}
		})
	}
}

type expiryAPI struct {
	calls int
	inner fixtureAPI
}

func (a *expiryAPI) get(ctx context.Context, endpoint string, out any) error {
	a.calls++
	if a.calls == 2 {
		<-ctx.Done()
		return ctx.Err()
	}
	return a.inner.get(ctx, endpoint, out)
}
func TestSignedSourceExpiryStopsAcquisition(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, a, _ := fixturePolicy()
		raw, _ := json.Marshal(p)
		p.policySHA256 = digest(raw)
		now := time.Now().UTC()
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		expires := now.Add(time.Second)
		signed := signFixture(t, sourceGrant{1, "private-source-read", p.policySHA256, now, expires}, priv)
		auth, err := verifySourceGrant(signed, pub, p.policySHA256, now)
		if err != nil {
			t.Fatal(err)
		}
		p.authorization = &auth
		api := &expiryAPI{inner: a}
		parent := privateParent(t)
		if _, err = resolvePrivateSource(context.Background(), p, api, parent); err == nil {
			t.Fatal("expired acquisition accepted")
		}
		if api.calls != 2 {
			t.Fatalf("unexpected API calls: %d", api.calls)
		}
		if !time.Now().Equal(expires) {
			t.Fatalf("acquisition not bounded by signed deadline: %v", time.Now().Sub(expires))
		}
		entries, err := os.ReadDir(parent)
		if err != nil || len(entries) != 0 {
			t.Fatal("expired acquisition left files", err)
		}
	})
}
func TestSignedSourceReceiptAndUnsignedCommand(t *testing.T) {
	p, api, _ := fixturePolicy()
	raw, _ := json.Marshal(p)
	pin := digest(raw)
	signed, pub, _ := signedFixture(t, pin, time.Now().UTC())
	f := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(f, raw, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := sourcePolicyFile(f, pin)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := verifySourceGrant(signed, pub, pin, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p.authorization = &auth
	parent := privateParent(t)
	dir, err := resolvePrivateSource(context.Background(), p, api, parent)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "source-receipt.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte(auth.GrantSHA256)) || !bytes.Contains(b, []byte(auth.AuthoritySHA256)) {
		t.Fatal("missing grant custody")
	}
	var out bytes.Buffer
	err = run([]string{"resolve-private-source", f, pin, parent}, strings.NewReader(""), &out)
	if err == nil || !strings.Contains(err.Error(), "usage:") || out.Len() != 0 {
		t.Fatal("unsigned CLI still admitted", err)
	}
}

type lateSourceAPI struct {
	calls int
	inner fixtureAPI
}

func (a *lateSourceAPI) get(ctx context.Context, endpoint string, out any) error {
	a.calls++
	if a.calls == 1 {
		time.Sleep(2 * time.Second)
	}
	return a.inner.get(ctx, endpoint, out)
}
func TestSignedSourceDeniesFurtherRequestsAfterLateCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, api, _ := fixturePolicy()
		raw, _ := json.Marshal(p)
		p.policySHA256 = digest(raw)
		now := time.Now().UTC()
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		signed := signFixture(t, sourceGrant{1, "private-source-read", p.policySHA256, now, now.Add(time.Second)}, priv)
		auth, err := verifySourceGrant(signed, pub, p.policySHA256, now)
		if err != nil {
			t.Fatal(err)
		}
		p.authorization = &auth
		late := &lateSourceAPI{inner: api}
		parent := privateParent(t)
		if _, err = resolvePrivateSource(context.Background(), p, late, parent); err == nil {
			t.Fatal("late acquisition accepted")
		}
		if late.calls != 1 {
			t.Fatalf("continued requests after expiry: %d", late.calls)
		}
		entries, err := os.ReadDir(parent)
		if err != nil || len(entries) != 0 {
			t.Fatal("late acquisition left files", err)
		}
	})
}
