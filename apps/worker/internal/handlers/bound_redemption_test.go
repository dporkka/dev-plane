package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	dbpkg "github.com/ai-dev-control-plane/db"
	"github.com/ai-dev-control-plane/runtimes"
)

type gateStore struct {
	calls                       int
	worker, reservation, digest string
	generation                  uint64
}

func (s *gateStore) RedeemBoundDispatch(_ context.Context, w, r string, g uint64, d string) error {
	s.calls++
	s.worker = w
	s.reservation = r
	s.generation = g
	s.digest = d
	return nil
}
func gateCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	caKey, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fixture"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, e := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if e != nil {
		t.Fatal(e)
	}
	root, e := x509.ParseCertificate(der)
	if e != nil {
		t.Fatal(e)
	}
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	uri, _ := url.Parse("spiffe://dev-plane/workers/build-1")
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, URIs: []*url.URL{uri}}
	leafDER, e := x509.CreateCertificate(rand.Reader, leaf, root, &key.PublicKey, caKey)
	if e != nil {
		t.Fatal(e)
	}
	pool := x509.NewCertPool()
	pool.AddCert(root)
	return tls.Certificate{Certificate: [][]byte{leafDER, der}, PrivateKey: key}, pool
}
func TestBoundRedemptionLiveLeaseAndMTLS(t *testing.T) {
	d := placementDB(t)
	if _, e := d.Exec("ALTER TABLE agent_runs ADD COLUMN task_id TEXT; CREATE TABLE tasks(id TEXT PRIMARY KEY,repository_id TEXT,deleted_at TIMESTAMP); INSERT INTO tasks VALUES('task','repo',NULL); UPDATE agent_runs SET task_id='task'"); e != nil {
		t.Fatal(e)
	}
	f := &placementFixture{t: t}
	p := &CanonicalRunPlacement{db: d, requester: f, config: placementConfigFixture(), custody: &placementCustodyFixture{}}
	cert, ca := gateCert(t)
	store := &gateStore{}
	srv := httptest.NewUnstartedServer(dbpkg.NewWorkerRedemptionHandler(store, ca))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca}
	srv.StartTLS()
	defer srv.Close()
	roots := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	g, e := NewBoundRedemptionGate(p, srv.URL+"/v1/worker-dispatch/redeem", roots, cert)
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	digest := strings.Repeat("a", 64)
	manager := NewRunLeaseManager(d, nil)
	e = manager.Execute(context.Background(), "run-1", func(ctx context.Context) error {
		return p.Execute(ctx, "run-1", func(ctx context.Context) error {
			s := runtimes.BoundCommandScope{WorkerID: "build-1", ReservationID: "reservation", Generation: 7, RunID: "run-1", RepositoryID: "repo", SessionID: "session", PlacementID: f.fence.ReservationID, PlacementEpoch: f.fence.Epoch, HolderSHA256: f.fence.HolderID}
			if e := g.Check(ctx, s); e != nil {
				t.Fatal(e)
			}
			for _, mutate := range []func(*runtimes.BoundCommandScope){func(s *runtimes.BoundCommandScope) { s.WorkerID = "other" }, func(s *runtimes.BoundCommandScope) { s.RepositoryID = "other" }, func(s *runtimes.BoundCommandScope) { s.PlacementEpoch++ }, func(s *runtimes.BoundCommandScope) { s.HolderSHA256 = digest }} {
				bad := s
				mutate(&bad)
				if e := g.Redeem(ctx, bad, digest); e == nil {
					t.Fatal("foreign scope redeemed")
				}
			}
			if e := g.Redeem(context.Background(), s, digest); e == nil {
				t.Fatal("missing lease redeemed")
			}
			if store.calls != 0 {
				t.Fatal("rejected scope reached controller")
			}
			if e := g.Redeem(ctx, s, digest); e != nil {
				t.Fatal(e)
			}
			if store.calls != 1 || store.worker != "build-1" || store.reservation != "reservation" || store.generation != 7 || store.digest != digest {
				t.Fatalf("wrong redeemed scope: %+v", store)
			}
			if _, e := d.Exec("UPDATE agent_runs SET recovery_review_required_at=CURRENT_TIMESTAMP WHERE id='run-1'"); e != nil {
				t.Fatal(e)
			}
			if e := g.Check(ctx, s); e == nil {
				t.Fatal("lost lease accepted")
			}
			if _, e := d.Exec("UPDATE agent_runs SET recovery_review_required_at=NULL,status='completed' WHERE id='run-1'"); e != nil {
				t.Fatal(e)
			}
			return nil
		})
	})
	if e != nil {
		t.Fatal(e)
	}
}
