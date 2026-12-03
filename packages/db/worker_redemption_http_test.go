package db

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
)

type redemptionProbe struct{ calls chan string }

func (p redemptionProbe) RedeemBoundDispatch(_ context.Context, id, res string, g uint64, digest string) error {
	p.calls <- id + ":" + res
	return nil
}
func makeRedemptionCA(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey, *x509.CertPool) {
	t.Helper()
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fixture worker CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, e := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	ca, e = x509.ParseCertificate(der)
	if e != nil {
		t.Fatal(e)
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	return ca, key, pool
}
func makeRedemptionClient(t *testing.T, ca *x509.Certificate, key *ecdsa.PrivateKey, identity string) tls.Certificate {
	t.Helper()
	client, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	uri, e := url.Parse(identity)
	if e != nil {
		t.Fatal(e)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, URIs: []*url.URL{uri}}
	der, e := x509.CreateCertificate(rand.Reader, cert, ca, &client.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	return tls.Certificate{Certificate: [][]byte{der, ca.Raw}, PrivateKey: client}
}
func TestWorkerRedemptionMTLS(t *testing.T) {
	ca, key, pool := makeRedemptionCA(t)
	probe := redemptionProbe{make(chan string, 10)}
	h := NewWorkerRedemptionHandler(probe, pool)
	srv := httptest.NewUnstartedServer(h)
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	srv.StartTLS()
	defer srv.Close()
	body := `{"reservation_id":"job","generation":2,"command_sha256":"` + strings.Repeat("a", 64) + `"}`
	request := func(cert *tls.Certificate, payload string) (int, error) {
		tr := srv.Client().Transport.(*http.Transport).Clone()
		if cert != nil {
			tr.TLSClientConfig.Certificates = []tls.Certificate{*cert}
		}
		defer tr.CloseIdleConnections()
		resp, e := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Post(srv.URL+"/v1/worker-dispatch/redeem", "application/json", strings.NewReader(payload))
		if e != nil {
			return 0, e
		}
		defer resp.Body.Close()
		return resp.StatusCode, nil
	}
	if _, e := request(nil, body); e == nil {
		t.Fatal("accepted missing client certificate")
	}
	badCA, badKey, _ := makeRedemptionCA(t)
	bad := makeRedemptionClient(t, badCA, badKey, "spiffe://dev-plane/workers/gertrude")
	if _, e := request(&bad, body); e == nil {
		t.Fatal("accepted untrusted client certificate")
	}
	wrong := makeRedemptionClient(t, ca, key, "spiffe://other/workers/gertrude")
	if status, e := request(&wrong, body); e != nil || status != http.StatusUnauthorized {
		t.Fatalf("wrong trust domain: %d %v", status, e)
	}
	good := makeRedemptionClient(t, ca, key, "spiffe://dev-plane/workers/gertrude")
	if status, e := request(&good, strings.Replace(body, `"generation":2`, `"worker_id":"other","generation":2`, 1)); e != nil || status != http.StatusBadRequest {
		t.Fatalf("payload identity accepted: %d %v", status, e)
	}
	if status, e := request(&good, body+" {}"); e != nil || status != http.StatusBadRequest {
		t.Fatalf("trailing JSON: %d %v", status, e)
	}
	if status, e := request(&good, body); e != nil || status != http.StatusNoContent {
		t.Fatalf("valid redemption: %d %v", status, e)
	}
	select {
	case got := <-probe.calls:
		if got != "gertrude:job" {
			t.Fatal(got)
		}
	default:
		t.Fatal("no DB call")
	}
	if len(probe.calls) != 0 {
		t.Fatal("rejected request reached redemption")
	}
}
