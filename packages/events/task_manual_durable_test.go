package events

import (
	"os"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func TestManualTaskConsumerPreservesDurableOnUnsubscribe(t *testing.T) {
	url := os.Getenv("DEV_PLANE_DISPOSABLE_NATS_URL")
	if url == "" {
		t.Skip("requires isolated disposable JetStream")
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
	if err := bus.CreateStreams(); err != nil {
		t.Fatal(err)
	}
	sub, err := bus.SubscribeManual("tasks.*", func(*nats.Msg) {})
	if err != nil {
		t.Fatal(err)
	}
	before, err := bus.JetStream().ConsumerInfo(StreamTasks, "tasks_star")
	if err != nil {
		t.Fatal(err)
	}
	if err := sub.Unsubscribe(); err != nil {
		t.Fatal(err)
	}
	after, err := bus.JetStream().ConsumerInfo(StreamTasks, "tasks_star")
	if err != nil {
		t.Fatalf("durable deleted after unsubscribe: %v", err)
	}
	if !before.Created.Equal(after.Created) {
		t.Fatal("durable recreated")
	}
	if err := bus.Publish(TaskCreated, []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	received := make(chan uint64, 1)
	sub, err = bus.SubscribeManual("tasks.*", func(m *nats.Msg) {
		md, e := m.Metadata()
		if e != nil {
			t.Error(e)
			return
		}
		if e := m.AckSync(); e != nil {
			t.Error(e)
			return
		}
		received <- md.Sequence.Stream
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := sub.Unsubscribe(); err != nil {
			t.Error(err)
		}
	}()
	select {
	case seq := <-received:
		if seq != 1 {
			t.Fatalf("sequence=%d", seq)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("message not delivered after rebind")
	}
	final, err := bus.JetStream().ConsumerInfo(StreamTasks, "tasks_star")
	if err != nil || !final.Created.Equal(before.Created) {
		t.Fatalf("durable changed after rebind: %+v %v", final, err)
	}
}
