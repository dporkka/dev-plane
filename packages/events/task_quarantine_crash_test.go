package events

import (
	"os"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

// Run each phase in a fresh process against the same isolated broker store.
// The first phase intentionally exits after durable quarantine but before ACK.
func TestTaskQuarantineCrashWindow(t *testing.T) {
	url := os.Getenv("DEV_PLANE_DISPOSABLE_NATS_URL")
	phase := os.Getenv("DEV_PLANE_QUARANTINE_CRASH_PHASE")
	if url == "" || phase == "" {
		t.Skip("requires isolated two-phase broker fixture")
	}
	bus, err := New(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := bus.Close(); err != nil {
			t.Error(err)
		}
	}()
	js := bus.JetStream()
	if phase == "before" {
		if err := bus.CreateStreams(); err != nil {
			t.Fatal(err)
		}
		if err := bus.PrepareTaskQuarantine(); err != nil {
			t.Fatal(err)
		}
		if _, err := js.AddConsumer(StreamTasks, &nats.ConsumerConfig{Durable: "tasks_star", DeliverSubject: "fixture.deliver.tasks", FilterSubject: "tasks.*", AckPolicy: nats.AckExplicitPolicy, DeliverPolicy: nats.DeliverAllPolicy, AckWait: time.Second, MaxDeliver: -1}); err != nil {
			t.Fatal(err)
		}
	} else if phase != "after" {
		t.Fatal("unknown test phase")
	}
	received := make(chan *nats.Msg, 1)
	sub, err := bus.SubscribeManual("tasks.*", func(m *nats.Msg) { received <- m })
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := sub.Unsubscribe(); err != nil {
			t.Error(err)
		}
	}()
	if phase == "before" {
		if err := bus.Publish(TaskCreated, []byte("synthetic poison")); err != nil {
			t.Fatal(err)
		}
	}
	var m *nats.Msg
	select {
	case m = <-received:
	case <-time.After(8 * time.Second):
		t.Fatal("source delivery missing")
	}
	md, err := m.Metadata()
	if err != nil || md.Sequence.Stream != 1 {
		t.Fatalf("source metadata %+v %v", md, err)
	}
	if phase == "before" && md.NumDelivered != 1 {
		t.Fatal("unexpected initial delivery")
	}
	if phase == "after" && md.NumDelivered < 2 {
		t.Fatal("not a redelivery")
	}
	if err := bus.QuarantineTaskEvent(m, "invalid_event"); err != nil {
		t.Fatal(err)
	}
	q, err := js.StreamInfo(TaskQuarantineStream)
	if err != nil || q.State.Msgs != 1 {
		t.Fatalf("quarantine state %+v %v", q, err)
	}
	raw, err := js.GetMsg(TaskQuarantineStream, q.State.FirstSeq)
	if err != nil {
		t.Fatal(err)
	}
	if phase == "before" {
		t.Logf("record durable; source sequence=%d delivery=%d quarantine sequence=%d; intentionally omit source ACK", md.Sequence.Stream, md.NumDelivered, raw.Sequence)
		return
	}
	if err := m.AckSync(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		info, err := js.StreamInfo(StreamTasks)
		if err != nil {
			t.Fatal(err)
		}
		if info.State.Msgs == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("source ACK did not settle")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Logf("recovered source sequence=%d delivery=%d; original quarantine record sequence=%d; exactly one durable record", md.Sequence.Stream, md.NumDelivered, raw.Sequence)
}
