package events

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func TestAccountBoundReplyIsolation(t *testing.T) {
	endpoint := os.Getenv("DEV_PLANE_DISPOSABLE_NATS_ACL_URL")
	if endpoint == "" {
		t.Skip("requires isolated authenticated NATS fixture")
	}
	connect := func(principal string) *Bus {
		t.Helper()
		u, err := url.Parse(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		u.User = url.UserPassword(principal, "fixture-only")
		bus, err := NewAccountBound(u.String(), BrokerIdentity{Account: "A", Principal: principal})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := bus.Close(); err != nil {
				t.Error(err)
			}
		})
		return bus
	}
	admin := connect("fixture_a_admin")
	if err := admin.CreateStreams(); err != nil {
		t.Fatal(err)
	}
	if err := admin.PrepareTaskQuarantine(); err != nil {
		t.Fatal(err)
	}
	worker := connect("fixture_a_worker")
	wantPrefix := fmt.Sprintf("_INBOX.dp.%x", sha256.Sum256([]byte("fixture_a_worker")))
	if worker.Conn().Opts.InboxPrefix != wantPrefix {
		t.Fatalf("account-bound client lacks principal-specific reply prefix")
	}
	producerPrefix := fmt.Sprintf("_INBOX.dp.%x", sha256.Sum256([]byte("fixture_a_producer")))
	denials := make(chan error, 8)
	producer, err := nats.Connect(endpoint, nats.UserInfo("fixture_a_producer", "fixture-only"),
		nats.CustomInboxPrefix(producerPrefix), nats.NoReconnect(), nats.Timeout(time.Second),
		nats.ErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, e error) {
			select {
			case denials <- e:
			default:
			}
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(producer.Close)
	p, err := producer.JetStream(nats.MaxWait(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Publish(TaskCreated, []byte("synthetic task")); err != nil {
		t.Fatalf("legitimate producer publish failed: %v", err)
	}
	sub, err := producer.SubscribeSync(wantPrefix + ".>")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Unsubscribe() }()
	if err := producer.FlushTimeout(time.Second); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-denials:
		if !strings.Contains(e.Error(), "Permissions Violation") {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("foreign reply subscription not denied")
	}
	subject := taskQuarantinePrefix + "synthetic-reply-isolation"
	marker := []byte("synthetic non-sensitive marker")
	if _, err := worker.JetStream().Publish(subject, marker); err != nil {
		t.Fatal(err)
	}
	r, err := worker.JetStream().GetLastMsg(TaskQuarantineStream, subject)
	if err != nil || r == nil || string(r.Data) != string(marker) {
		t.Fatalf("legitimate worker readback failed: %v", err)
	}
	if m, err := sub.NextMsg(200 * time.Millisecond); m != nil || err == nil {
		t.Fatal("foreign reply was delivered")
	}
}
