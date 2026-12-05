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

// Uses synthetic users and payloads on the disposable, authenticated fixture only.
func TestAccountBoundReplyIsolation(t *testing.T) {
	endpoint := os.Getenv("DEV_PLANE_DISPOSABLE_NATS_ACL_URL")
	if endpoint == "" {
		t.Skip("requires isolated NATS account ACL fixture")
	}
	bound := func(user string) *Bus {
		t.Helper()
		u, e := url.Parse(endpoint)
		if e != nil {
			t.Fatal(e)
		}
		u.User = url.UserPassword(user, "fixture-only")
		b, e := NewAccountBound(u.String(), BrokerIdentity{Account: "A", Principal: user})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			if err := b.Close(); err != nil {
				t.Error(err)
			}
		})
		return b
	}
	admin := bound("fixture_a_admin")
	if err := admin.CreateStreams(); err != nil {
		t.Fatal(err)
	}
	if err := admin.PrepareTaskQuarantine(); err != nil {
		t.Fatal(err)
	}
	worker := bound("fixture_a_worker")
	prefix := func(user string) string { return fmt.Sprintf("_INBOX.devplane.%x", sha256.Sum256([]byte(user))) }
	if worker.Conn().Opts.InboxPrefix != prefix("fixture_a_worker") {
		t.Fatal("worker has unexpected reply namespace")
	}
	producer, err := nats.Connect(endpoint, nats.UserInfo("fixture_a_producer", "fixture-only"), nats.CustomInboxPrefix(prefix("fixture_a_producer")), nats.Timeout(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(producer.Close)
	p, err := producer.JetStream(nats.MaxWait(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Publish(TaskCreated, []byte("synthetic task")); err != nil {
		t.Fatal("legitimate producer publish failed", err)
	}
	denials := make(chan error, 8)
	producer.SetErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, e error) {
		select {
		case denials <- e:
		default:
		}
	})
	sub, err := producer.SubscribeSync(prefix("fixture_a_worker") + ".>")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sub.Unsubscribe() })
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
	subj := taskQuarantinePrefix + "synthetic-reply"
	if _, err := admin.JetStream().Publish(subj, []byte("fixture-only-marker")); err != nil {
		t.Fatal(err)
	}
	r, err := worker.JetStream().GetLastMsg(TaskQuarantineStream, subj)
	if err != nil || string(r.Data) != "fixture-only-marker" {
		t.Fatalf("legitimate worker readback failed: %v", err)
	}
	if _, err := sub.NextMsg(150 * time.Millisecond); err == nil {
		t.Fatal("foreign reply received")
	}
	if _, err := p.GetLastMsg(TaskQuarantineStream, subj); err == nil {
		t.Fatal("producer direct quarantine read accepted")
	}
	t.Log("legitimate publication and bound worker readback; direct and foreign reply access denied")
}
