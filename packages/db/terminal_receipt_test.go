package db

import (
	"context"
	"crypto/ed25519"
	"strings"
	"sync"
	"testing"
	"time"

	rp "github.com/ai-dev-control-plane/repoprotocol"
)

func exerciseTerminalReceipt(t *testing.T, a *DB, x TrustedDispatchAssignment, key ed25519.PrivateKey) {
	t.Helper()
	ctx := context.Background()
	record := x.Receipt.Record
	record.State = rp.CIStateTerminal
	record.Outcome = rp.CIOutcomePassed
	code := 0
	record.ExitCode = &code
	record.StartedAt = record.AssignedAt
	record.FinishedAt = time.Now().UTC()
	terminal, e := rp.SignRemoteCIReceipt(record, x.Policy.SignerKeyID, key)
	if e != nil {
		t.Fatal(e)
	}
	hostPolicy, host, hostKey := hostFixture(t, x, terminal)
	complete := func(orig, term rp.RemoteCIReceipt, p rp.RemoteCIPolicy, g uint64, d string) error {
		return a.CompleteQuiescentAssignedDispatch(ctx, x.WorkerID, x.ReservationID, g, d, p, orig, term, hostPolicy, host)
	}
	deny := func(name string, e error) {
		t.Helper()
		if e == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	state := func(want string, count int) {
		t.Helper()
		var s string
		var n int
		if e := a.QueryRowContext(ctx, "SELECT status FROM worker_dispatch_reservations WHERE worker_id=$1 AND reservation_id=$2", x.WorkerID, x.ReservationID).Scan(&s); e != nil || s != want {
			t.Fatalf("dispatch %s %v", s, e)
		}
		if e := a.QueryRowContext(ctx, "SELECT COUNT(*) FROM scheduler_terminal_receipts WHERE worker_id=$1 AND reservation_id=$2", x.WorkerID, x.ReservationID).Scan(&n); e != nil || n != count {
			t.Fatalf("receipts %d %v", n, e)
		}
	}
	deny("wrong generation", complete(x.Receipt, terminal, x.Policy, x.Generation+1, x.CommandSHA256))
	deny("wrong command", complete(x.Receipt, terminal, x.Policy, x.Generation, strings.Repeat("b", 64)))
	deny("assigned nonterminal", complete(x.Receipt, x.Receipt, x.Policy, x.Generation, x.CommandSHA256))
	bad := terminal
	bad.Signature = "bad"
	deny("bad signature", complete(x.Receipt, bad, x.Policy, x.Generation, x.CommandSHA256))
	modified := record
	modified.AttemptID = "foreign"
	bad, e = rp.SignRemoteCIReceipt(modified, x.Policy.SignerKeyID, key)
	if e != nil {
		t.Fatal(e)
	}
	deny("foreign signed attempt", complete(x.Receipt, bad, x.Policy, x.Generation, x.CommandSHA256))
	modified = record
	modified.HeadSHA = strings.Repeat("e", 40)
	bad, e = rp.SignRemoteCIReceipt(modified, x.Policy.SignerKeyID, key)
	if e != nil {
		t.Fatal(e)
	}
	deny("foreign signed head", complete(x.Receipt, bad, x.Policy, x.Generation, x.CommandSHA256))
	original := x.Receipt.Record
	original.QueuedAt = original.QueuedAt.Add(-time.Second)
	other, e := rp.SignRemoteCIReceipt(original, x.Policy.SignerKeyID, key)
	if e != nil {
		t.Fatal(e)
	}
	deny("replacement original receipt", complete(other, terminal, x.Policy, x.Generation, x.CommandSHA256))
	modified = record
	modified.Outcome = rp.CIOutcomeCanceled
	modified.ExitCode = nil
	modified.StartedAt = time.Time{}
	bad, e = rp.SignRemoteCIReceipt(modified, x.Policy.SignerKeyID, key)
	if e != nil {
		t.Fatal(e)
	}
	deny("no execution start", complete(x.Receipt, bad, x.Policy, x.Generation, x.CommandSHA256))
	deny("provider-only completion", a.CompleteAssignedDispatch(ctx, x.WorkerID, x.ReservationID, x.Generation, x.CommandSHA256, x.Policy, x.Receipt, terminal))
	finishHost := func(p HostQuiescencePolicy, h HostQuiescenceReceipt) error {
		return a.CompleteQuiescentAssignedDispatch(ctx, x.WorkerID, x.ReservationID, x.Generation, x.CommandSHA256, x.Policy, x.Receipt, terminal, p, h)
	}
	deny("missing host proof", finishHost(hostPolicy, HostQuiescenceReceipt{}))
	badHost := host
	badHost.Signature = "bad"
	deny("bad host signature", finishHost(hostPolicy, badHost))
	badHost = host
	badHost.Record.WorkerID = "other"
	deny("wrong host worker", finishHost(hostPolicy, signHostFixture(t, badHost, hostKey)))
	badHost = host
	badHost.Record.ReservationID = "other"
	deny("wrong host reservation", finishHost(hostPolicy, signHostFixture(t, badHost, hostKey)))
	badHost = host
	badHost.Record.Generation++
	deny("wrong host generation", finishHost(hostPolicy, signHostFixture(t, badHost, hostKey)))
	badHost = host
	badHost.Record.TerminalSHA256 = strings.Repeat("f", 64)
	deny("wrong terminal digest", finishHost(hostPolicy, signHostFixture(t, badHost, hostKey)))
	badHost = host
	badHost.Record.ObservedAt = record.FinishedAt.Add(-time.Second)
	deny("host proof before finish", finishHost(hostPolicy, signHostFixture(t, badHost, hostKey)))
	badHost = host
	badHost.Record.ObservedAt = time.Now().Add(time.Hour)
	deny("future host proof", finishHost(hostPolicy, signHostFixture(t, badHost, hostKey)))
	samePolicy := hostPolicy
	samePolicy.PublicKey = x.Policy.PublicKey
	deny("provider key cannot attest host", finishHost(samePolicy, signHostFixture(t, host, key)))
	var hostCount int
	if e := a.QueryRowContext(ctx, "SELECT COUNT(*) FROM scheduler_host_quiescence_receipts WHERE worker_id=$1 AND reservation_id=$2", x.WorkerID, x.ReservationID).Scan(&hostCount); e != nil || hostCount != 0 {
		t.Fatalf("host proof unexpectedly stored: %d %v", hostCount, e)
	}
	state("dispatched", 0)
	if actualTerminal, actualPolicy, actualHost, ok := kernelHostReceiptFixture(t, x, key); ok {
		terminal, hostPolicy, host = actualTerminal, actualPolicy, actualHost
		t.Log("using kernel-observed cgroup receipt in atomic completion transaction")
	}
	// Retain old generation through drain; terminal completion is reconciliation,
	// not new dispatch admission.
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results <- complete(x.Receipt, terminal, x.Policy, x.Generation, x.CommandSHA256)
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	winners := 0
	for e := range results {
		if e == nil {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("completion winners=%d", winners)
	}
	state("completed", 1)
	if e := a.QueryRowContext(ctx, "SELECT COUNT(*) FROM scheduler_host_quiescence_receipts WHERE worker_id=$1 AND reservation_id=$2", x.WorkerID, x.ReservationID).Scan(&hostCount); e != nil || hostCount != 1 {
		t.Fatalf("host proof missing: %d %v", hostCount, e)
	}

	deny("receipt replay", complete(x.Receipt, terminal, x.Policy, x.Generation, x.CommandSHA256))
	var outcome string
	if e := a.QueryRowContext(ctx, "SELECT outcome FROM scheduler_terminal_receipts WHERE worker_id=$1 AND reservation_id=$2", x.WorkerID, x.ReservationID).Scan(&outcome); e != nil || outcome != "passed" {
		t.Fatalf("receipt outcome %s %v", outcome, e)
	}
}
