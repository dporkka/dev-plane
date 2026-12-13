// Package identitycontract is a reference policy for already authenticated
// human identities. It is not a token verifier or an HTTP authentication layer.
package identitycontract

type Policy struct {
	Issuer   string
	Audience string
	Tenant   string
	Now      int64
}
type Identity struct {
	Issuer   string
	Audience string
	Subject  string
	Kind     string
}
type Session struct {
	Issuer   string
	Audience string
	Subject  string
	ID       string
	Active   bool
	Issued   int64
	Expires  int64
}
type Membership struct {
	Issuer  string
	Subject string
	Tenant  string
	Active  bool
}

// Input MUST be assembled by trusted server-side code from verified identity,
// live session state and authoritative application membership, never HTTP JSON.
type Input struct {
	Policy     Policy
	Identity   Identity
	Session    Session
	Membership Membership
}
type Principal struct {
	Issuer    string
	Subject   string
	Tenant    string
	SessionID string
}

const maxTimestamp = int64(253402300799)

func identifier(s string) bool {
	if len(s) == 0 || len(s) > 256 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 33 || s[i] > 126 {
			return false
		}
	}
	return true
}
func timestamp(n int64) bool { return n > 0 && n <= maxTimestamp }

// Resolve only binds a human identity to an active tenant membership.
// A successful result grants no operation-specific permissions.
func Resolve(in Input) (Principal, bool) {
	p, i, s, m := in.Policy, in.Identity, in.Session, in.Membership
	if !identifier(p.Issuer) || !identifier(p.Audience) || !identifier(p.Tenant) || !identifier(i.Subject) || !identifier(s.ID) {
		return Principal{}, false
	}
	if i.Kind != "human" || i.Issuer != p.Issuer || i.Audience != p.Audience {
		return Principal{}, false
	}
	if !s.Active || s.Issuer != i.Issuer || s.Audience != i.Audience || s.Subject != i.Subject || !timestamp(p.Now) || !timestamp(s.Issued) || !timestamp(s.Expires) || s.Issued > p.Now || s.Expires <= p.Now {
		return Principal{}, false
	}
	if !m.Active || m.Issuer != i.Issuer || m.Subject != i.Subject || m.Tenant != p.Tenant {
		return Principal{}, false
	}
	return Principal{Issuer: i.Issuer, Subject: i.Subject, Tenant: p.Tenant, SessionID: s.ID}, true
}
