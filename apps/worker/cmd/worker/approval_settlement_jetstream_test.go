package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/events"
	"github.com/nats-io/nats.go"
)

func TestApprovalSettlementRetainsDelivery(t *testing.T) {
	url := os.Getenv("DEV_PLANE_DISPOSABLE_NATS_URL")
	if url == "" {
		t.Skip("requires isolated disposable JetStream")
	}
	bus, err := events.New(url)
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
	if _, err := bus.JetStream().AddConsumer(events.StreamTasks, &nats.ConsumerConfig{Durable: "tasks_star", DeliverSubject: "fixture.approval.delivery", FilterSubject: "tasks.*", AckPolicy: nats.AckExplicitPolicy, DeliverPolicy: nats.DeliverAllPolicy, AckWait: time.Second, MaxDeliver: -1}); err != nil {
		t.Fatal(err)
	}
	gate := newApprovalSettlement(context.Background())
	defer gate.stopAndWait()
	entered := make(chan struct{})
	handler := gate.wrap(func(ctx context.Context, _ *nats.Msg) error {
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	})
	passive := func(m *nats.Msg) error { return m.AckSync() }
	sub, err := subscribeTaskEvents(bus, nil, passive, handler, passive, passive)
	if err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(events.TaskApproved, []byte(`{"task_id":"fixture","status":"approved"}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("missing approval delivery")
	}
	gate.stopAndWait()
	if err := sub.Unsubscribe(); err != nil {
		t.Fatal(err)
	}
	info, err := bus.JetStream().StreamInfo(events.StreamTasks)
	if err != nil || info.State.Msgs != 1 {
		t.Fatalf("source not retained: %+v %v", info, err)
	}
	q, err := bus.JetStream().StreamInfo(events.TaskQuarantineStream)
	if err != nil || q.State.Msgs != 0 {
		t.Fatalf("shutdown incorrectly quarantined approval: %+v %v", q, err)
	}
	replay := make(chan uint64, 1)
	sub, err = subscribeTaskEvents(bus, nil, passive, func(m *nats.Msg) error {
		md, err := m.Metadata()
		if err != nil {
			return err
		}
		if err := m.AckSync(); err != nil {
			return err
		}
		replay <- md.Sequence.Stream
		return nil
	}, passive, passive)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := sub.Unsubscribe(); err != nil {
			t.Error(err)
		}
	}()
	select {
	case seq := <-replay:
		if seq != 1 {
			t.Fatalf("wrong redelivery: %d", seq)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("approval not redelivered")
	}
	t.Log("interrupted approval retained and same stream sequence redelivered without republish")
}
