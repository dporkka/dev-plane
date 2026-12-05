package events

import (
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

// Fixture principals and passwords are synthetic and isolated. This proves
// broker-side isolation, not production account identity or ACL deployment.
func TestTaskQuarantineAccountIsolation(t *testing.T) {
	url := os.Getenv("DEV_PLANE_DISPOSABLE_NATS_ACL_URL")
	if url == "" {
		t.Skip("requires isolated NATS account ACL fixture")
	}
	connect := func(user string) *nats.Conn {
		c, err := nats.Connect(url, nats.UserInfo(user, "fixture-only"), nats.Timeout(time.Second), nats.CustomInboxPrefix(fmt.Sprintf("_INBOX.devplane.%x", sha256.Sum256([]byte(user)))))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.Close)
		return c
	}
	admin := connect("fixture_a_admin")
	other := connect("fixture_b_admin")
	a, err := admin.JetStream(nats.MaxWait(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	b, err := other.JetStream(nats.MaxWait(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	for _, js := range []nats.JetStreamContext{a, b} {
		cfg := taskQuarantineConfig()
		if _, err := js.AddStream(&cfg); err != nil {
			t.Fatal(err)
		}
	}
	subj := taskQuarantinePrefix + "fixture"
	if _, err := a.Publish(subj, []byte("account-A-only")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Publish(subj, []byte("account-B-only")); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		js   nats.JetStreamContext
		want string
	}{{a, "account-A-only"}, {b, "account-B-only"}} {
		r, err := row.js.GetLastMsg(TaskQuarantineStream, subj)
		if err != nil || string(r.Data) != row.want {
			t.Fatalf("account isolation failure: %v", err)
		}
	}
	worker := connect("fixture_a_worker")
	w, err := worker.JetStream(nats.MaxWait(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.StreamInfo(TaskQuarantineStream); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Publish(taskQuarantinePrefix+"worker", []byte("allowed")); err != nil {
		t.Fatal(err)
	}
	if r, err := w.GetLastMsg(TaskQuarantineStream, taskQuarantinePrefix+"worker"); err != nil || string(r.Data) != "allowed" {
		t.Fatalf("worker readback: %v", err)
	}
	if err := w.DeleteStream(TaskQuarantineStream); err == nil {
		t.Fatal("worker can delete stream")
	}
	if err := w.PurgeStream(TaskQuarantineStream); err == nil {
		t.Fatal("worker can purge stream")
	}
	producer := connect("fixture_a_producer")
	violations := make(chan error, 8)
	producer.SetErrorHandler(func(_ *nats.Conn, _ *nats.Subscription, err error) {
		select {
		case violations <- err:
		default:
		}
	})
	p, err := producer.JetStream(nats.MaxWait(300 * time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.GetLastMsg(TaskQuarantineStream, subj); err == nil {
		t.Fatal("producer can read quarantined payload")
	}
	select {
	case <-violations:
	case <-time.After(time.Second):
		t.Fatal("missing broker permission violation")
	}
	if err := producer.Publish(subj, []byte("forbidden")); err != nil {
		t.Fatal(err)
	}
	if err := producer.Flush(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-violations:
	case <-time.After(time.Second):
		t.Fatal("missing broker publish denial")
	}
	info, err := a.StreamInfo(TaskQuarantineStream)
	if err != nil || info.State.Msgs != 2 {
		t.Fatalf("unauthorized mutation: %+v %v", info, err)
	}
	t.Log("account A/B isolated identical subjects; worker allowed verified read/write, denied stream deletion/purge; producer denied quarantine read/write")
}
