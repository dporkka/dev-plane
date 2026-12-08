package events

import (
	"os"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func TestTaskQuarantineRejectsMutableRetention(t *testing.T) {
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
	js := bus.JetStream()
	// Only test-owned streams on an isolated server are touched.
	cfg := taskQuarantineConfig()
	cfg.DenyDelete = false
	cfg.DenyPurge = false
	cfg.AllowRollup = true
	if _, err := js.AddStream(&cfg); err != nil {
		t.Fatal(err)
	}
	if err := bus.PrepareTaskQuarantine(); err == nil {
		t.Fatal("accepted mutable quarantine policy")
	}
	if err := js.DeleteStream(TaskQuarantineStream); err != nil {
		t.Fatal(err)
	}
	if err := bus.PrepareTaskQuarantine(); err != nil {
		t.Fatal(err)
	}
	ack, err := js.Publish(taskQuarantinePrefix+"fixture", []byte("durable fixture"))
	if err != nil {
		t.Fatal(err)
	}
	if err := js.DeleteMsg(TaskQuarantineStream, ack.Sequence); err == nil {
		t.Fatal("quarantine message deleted")
	}
	if err := js.PurgeStream(TaskQuarantineStream); err == nil {
		t.Fatal("quarantine stream purged")
	}
	msg := nats.NewMsg(taskQuarantinePrefix + "other")
	msg.Header.Set(nats.MsgRollup, nats.MsgRollupAll)
	msg.Data = []byte("rollup attempt")
	if _, err := js.PublishMsg(msg); err == nil {
		t.Fatal("rollup accepted")
	}
	stored, err := js.GetMsg(TaskQuarantineStream, ack.Sequence)
	if err != nil || string(stored.Data) != "durable fixture" {
		t.Fatalf("retained record: %+v %v", stored, err)
	}
	info, err := js.StreamInfo(TaskQuarantineStream)
	if err != nil || info.State.Msgs != 1 {
		t.Fatalf("unexpected stream state: %+v %v", info, err)
	}
	// No expiry or eviction by age.
	if info.Config.MaxAge != time.Duration(0) {
		t.Fatal("quarantine expires")
	}
}
