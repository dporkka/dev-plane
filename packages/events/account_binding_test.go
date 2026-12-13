package events

import (
	"github.com/nats-io/nats.go"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestAccountBoundBusRejectsWrongIdentity(t *testing.T) {
	endpoint := os.Getenv("DEV_PLANE_DISPOSABLE_NATS_ACL_URL")
	if endpoint == "" {
		t.Skip("requires isolated NATS accounts")
	}
	for _, tc := range []struct {
		name, user, account, principal, domain string
		ok                                     bool
	}{
		{"correct restricted principal", "fixture_a_worker", "A", "fixture_a_worker", "", true},
		{"wrong account", "fixture_b_admin", "A", "fixture_b_admin", "", false},
		{"wrong principal", "fixture_a_admin", "A", "fixture_a_worker", "", false},
		{"wrong domain", "fixture_a_admin", "A", "fixture_a_admin", "other", false},
		{"empty account", "fixture_a_admin", "", "fixture_a_admin", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, err := url.Parse(endpoint)
			if err != nil {
				t.Fatal(err)
			}
			u.User = url.UserPassword(tc.user, "fixture-only")
			b, err := NewAccountBound(u.String(), BrokerIdentity{Account: tc.account, Principal: tc.principal, Domain: tc.domain})
			if b != nil {
				defer func() {
					if e := b.Close(); e != nil {
						t.Error(e)
					}
				}()
			}
			if tc.ok && (err != nil || b == nil) {
				t.Fatalf("expected accepted identity: %v", err)
			}
			if !tc.ok && (err == nil || b != nil) {
				t.Fatal("unexpected accepted identity")
			}
		})
	}
}

func TestAccountBoundRestrictedTaskDisposition(t *testing.T) {
	endpoint := os.Getenv("DEV_PLANE_DISPOSABLE_NATS_ACL_URL")
	if endpoint == "" {
		t.Skip("requires isolated NATS accounts")
	}
	connect := func(user string) *Bus {
		u, err := url.Parse(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		u.User = url.UserPassword(user, "fixture-only")
		b, err := NewAccountBound(u.String(), BrokerIdentity{Account: "A", Principal: user, Domain: ""})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := b.Close(); err != nil {
				t.Error(err)
			}
		})
		return b
	}
	admin := connect("fixture_a_admin")
	if err := admin.CreateStreams(); err != nil {
		t.Fatal(err)
	}
	if err := admin.PrepareTaskQuarantine(); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.JetStream().AddConsumer(StreamTasks, &nats.ConsumerConfig{
		Durable: "tasks_star", DeliverSubject: "fixture.deliver.tasks", FilterSubject: "tasks.*",
		AckPolicy: nats.AckExplicitPolicy, DeliverPolicy: nats.DeliverAllPolicy, MaxDeliver: -1,
	}); err != nil {
		t.Fatal(err)
	}
	worker := connect("fixture_a_worker")
	if worker.Conn().Opts.AllowReconnect {
		t.Fatal("unchecked reconnect allowed")
	}
	if err := worker.PrepareTaskQuarantine(); err != nil {
		t.Fatal(err)
	}
	received := make(chan *nats.Msg, 1)
	sub, err := worker.SubscribeManual("tasks.*", func(m *nats.Msg) { received <- m })
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := sub.Unsubscribe(); err != nil {
			t.Error(err)
		}
	}()
	if err := admin.Publish(TaskCreated, []byte("synthetic invalid task")); err != nil {
		t.Fatal(err)
	}
	var msg *nats.Msg
	select {
	case msg = <-received:
	case <-time.After(3 * time.Second):
		t.Fatal("restricted worker did not receive")
	}
	if err := worker.QuarantineTaskEvent(msg, "invalid_event"); err != nil {
		t.Fatal(err)
	}
	if err := msg.AckSync(); err != nil {
		t.Fatal(err)
	}
	info, err := admin.JetStream().StreamInfo(TaskQuarantineStream)
	if err != nil || info.State.Msgs != 1 {
		t.Fatalf("quarantine record state: %+v %v", info, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		src, err := admin.JetStream().StreamInfo(StreamTasks)
		if err != nil {
			t.Fatal(err)
		}
		if src.State.Msgs == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("source ACK not committed")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Log("verified restricted account principal bound to task durable; stored quarantine and acknowledged source without create/delete/purge authority")
}
