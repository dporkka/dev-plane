package db

import (
	"context"
	"crypto/tls"
	"fmt"
	"github.com/ai-dev-control-plane/scheduler"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWorkerRedemptionHTTPPostgres(t *testing.T) {
	dsn := os.Getenv("DEVPLANE_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	if err := validateEvidenceMergeTestDSN(dsn); err != nil {
		t.Fatal(err)
	}
	a, err := New(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = requireEvidenceMergeTestDatabase(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err = a.RunMigrations("migrations"); err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("http-fixture-%d", time.Now().UnixNano())
	if err = a.RegisterWorker(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err = a.EnrollWorkerInventory(ctx, id, "fixture-root", "fixture-fast"); err != nil {
		t.Fatal(err)
	}
	observe := func(g, seq uint64) {
		t.Helper()
		now := time.Now().UTC()
		r := scheduler.NLCBuildInventory{SchemaVersion: 1, NodeID: id, Sequence: seq, ObservedAtMS: now.UnixMilli(), Healthy: true, Traits: []string{"workload.build-only"}, Storage: &scheduler.WorkerVolumeReport{Generation: g, Primary: scheduler.WorkerVolume{UUID: "fixture-root", FreeMiB: 61440}, Fast: scheduler.WorkerVolume{UUID: "fixture-fast", FreeMiB: 61440}}}
		e := scheduler.WorkerInventoryEvidence{NodeID: id, Generation: g, ObservedAt: now, Complete: true}
		if err := a.AcceptBoundInventory(ctx, id, "nlc.placement.inventory."+id, r, e); err != nil {
			t.Fatal(err)
		}
	}
	observe(1, 1)
	if err = a.TransitionBoundWorker(ctx, id, 1, scheduler.WorkerReady); err != nil {
		t.Fatal(err)
	}
	observe(2, 2)
	hash := strings.Repeat("a", 64)
	if err = a.ReserveBoundDispatch(ctx, id, "fixture-job", 2, hash, 1, 1); err != nil {
		t.Fatal(err)
	}
	ca, key, pool := makeRedemptionCA(t)
	srv := httptest.NewUnstartedServer(NewWorkerRedemptionHandler(a, pool))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	srv.StartTLS()
	defer srv.Close()
	good := makeRedemptionClient(t, ca, key, "spiffe://dev-plane/workers/"+id)
	other := makeRedemptionClient(t, ca, key, "spiffe://dev-plane/workers/other-fixture")
	request := func(cert tls.Certificate, digest string) (int, error) {
		tr := srv.Client().Transport.(*http.Transport).Clone()
		defer tr.CloseIdleConnections()
		tr.TLSClientConfig.Certificates = []tls.Certificate{cert}
		body := fmt.Sprintf(`{"reservation_id":"fixture-job","generation":2,"command_sha256":"%s"}`, digest)
		r, e := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Post(srv.URL+"/v1/worker-dispatch/redeem", "application/json", strings.NewReader(body))
		if e != nil {
			return 0, e
		}
		defer r.Body.Close()
		return r.StatusCode, nil
	}
	if s, e := request(other, hash); e != nil || s != http.StatusConflict {
		t.Fatalf("wrong worker %d %v", s, e)
	}
	if s, e := request(good, strings.Repeat("b", 64)); e != nil || s != http.StatusConflict {
		t.Fatalf("wrong digest %d %v", s, e)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			s, e := request(good, hash)
			if e != nil {
				t.Error(e)
			}
			results <- s
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	winners, denials := 0, 0
	for s := range results {
		if s == 204 {
			winners++
		} else if s == 409 {
			denials++
		}
	}
	if winners != 1 || denials != 1 {
		t.Fatalf("winners=%d denied=%d", winners, denials)
	}
	var state string
	if err = a.QueryRowContext(ctx, "SELECT status FROM worker_dispatch_reservations WHERE worker_id=$1 AND reservation_id=$2", id, "fixture-job").Scan(&state); err != nil || state != "dispatched" {
		t.Fatalf("state %s %v", state, err)
	}
	srv.Close()
	if err = a.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := New(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err = requireEvidenceMergeTestDatabase(ctx, b); err != nil {
		t.Fatal(err)
	}
	if err = b.RedeemBoundDispatch(ctx, id, "fixture-job", 2, hash); err == nil {
		t.Fatal("replay accepted after controller reconnect")
	}
}
