package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

func TestSourceRevocationCanonicalIdentity(t *testing.T) {
	p, _, _ := fixturePolicy()
	raw, _ := json.Marshal(p)
	now := time.Now().UTC()
	signed, pub, _ := signedFixture(t, digest(raw), now)
	a, err := verifySourceGrant(signed, pub, digest(raw), now)
	if err != nil {
		t.Fatal(err)
	}
	var pretty bytes.Buffer
	if err = json.Indent(&pretty, signed, "", "  "); err != nil {
		t.Fatal(err)
	}
	b, err := verifySourceGrant(pretty.Bytes(), pub, digest(raw), now)
	if err != nil {
		t.Fatal(err)
	}
	if a.GrantID == "" || a.GrantID != b.GrantID || a.GrantSHA256 == b.GrantSHA256 {
		t.Fatal("grant identity must ignore whitespace while receipt preserves exact bytes")
	}
	state := sourceRevocationState{Version: 1, AuthoritySHA256: a.AuthoritySHA256, RevokedGrants: []string{}}
	verify := func(key ed25519.PublicKey, s sourceRevocationState, auth sourceAuthorization) error {
		raw, err := json.Marshal(s)
		if err != nil {
			return err
		}
		return verifySourceRevocation(raw, key, auth)
	}
	if err = verify(pub, state, a); err != nil {
		t.Fatal(err)
	}
	state.RevokedGrants = []string{a.GrantID}
	for _, auth := range []sourceAuthorization{a, b} {
		if err = verify(pub, state, auth); err == nil {
			t.Fatal("revoked grant admitted")
		}
	}
	other, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	state.RevokedGrants = []string{}
	if err = verify(other, state, a); err == nil {
		t.Fatal("rotated authority admitted old grant")
	}
	state.RevokedGrants = nil
	if err = verify(pub, state, a); err == nil {
		t.Fatal("null list admitted")
	}
	state.RevokedGrants = []string{a.GrantID, a.GrantID}
	if err = verify(pub, state, a); err == nil {
		t.Fatal("duplicate ID admitted")
	}
	if err = verifySourceRevocation([]byte(`{"version":1,"version":1}`), pub, a); err == nil {
		t.Fatal("ambiguous manifest admitted")
	}
}

type revokingSourceAPI struct {
	inner  fixtureAPI
	calls  int
	revoke func()
}

func (a *revokingSourceAPI) get(ctx context.Context, endpoint string, out any) error {
	a.calls++
	err := a.inner.get(ctx, endpoint, out)
	a.revoke()
	return err
}
func TestSourceRevocationStopsRequestsAndPublication(t *testing.T) {
	p, api, _ := fixturePolicy()
	raw, _ := json.Marshal(p)
	p.policySHA256 = digest(raw)
	now := time.Now().UTC()
	signed, pub, _ := signedFixture(t, p.policySHA256, now)
	auth, err := verifySourceGrant(signed, pub, p.policySHA256, now)
	if err != nil {
		t.Fatal(err)
	}
	p.authorization = &auth
	revoked := false
	p.authorityCheck = func() error {
		if revoked {
			return errors.New("revoked fixture grant")
		}
		return nil
	}
	adapter := &revokingSourceAPI{inner: api, revoke: func() { revoked = true }}
	parent := privateParent(t)
	if _, err = resolvePrivateSource(context.Background(), p, adapter, parent); err == nil {
		t.Fatal("revoked source admitted")
	}
	if adapter.calls != 1 {
		t.Fatalf("continued requests after revocation: %d", adapter.calls)
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatal("revoked acquisition left files", err)
	}
}
