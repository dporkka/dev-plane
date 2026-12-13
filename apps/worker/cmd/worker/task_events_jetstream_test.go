package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/ai-dev-control-plane/events"
	"github.com/ai-dev-control-plane/worker/internal/handlers"
	_ "github.com/mattn/go-sqlite3"
	"github.com/nats-io/nats.go"
)

func TestTaskConsumerJetStreamRecovery(t *testing.T) {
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
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`
 CREATE TABLE tasks(id TEXT PRIMARY KEY, status TEXT NOT NULL, updated_at DATETIME, deleted_at DATETIME);
 INSERT INTO tasks(id,status) VALUES('task-1','backlog');
 CREATE TRIGGER fail_write BEFORE UPDATE ON tasks BEGIN SELECT RAISE(ABORT,'fixture transient write failure'); END;
 `); err != nil {
		t.Fatal(err)
	}
	handler := handlers.NewTaskHandler(db, slog.Default())
	type observation struct {
		seq, delivery uint64
		err           error
	}
	observed := make(chan observation, 8)
	created := func(msg *nats.Msg) error {
		md, err := msg.Metadata()
		if err != nil {
			return err
		}
		err = handler.HandleTaskCreated(msg)
		observed <- observation{md.Sequence.Stream, md.NumDelivered, err}
		return err
	}
	passive := func(m *nats.Msg) error { return m.Ack() }
	sub, err := subscribeTaskEvents(bus, slog.Default(), created, passive, passive, passive)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := sub.Drain(); err != nil {
			t.Error(err)
		}
	}()
	if err := bus.Conn().Flush(); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(events.TaskEvent{TaskID: "task-1", Status: "backlog"})
	if err := bus.Publish(events.TaskCreated, payload); err != nil {
		t.Fatal(err)
	}
	select {
	case first := <-observed:
		if first.err == nil || first.seq != 1 || first.delivery != 1 {
			t.Fatalf("first delivery: %+v", first)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first delivery missing")
	}
	var state string
	if err := db.QueryRow("SELECT status FROM tasks WHERE id='task-1'").Scan(&state); err != nil || state != "backlog" {
		t.Fatalf("state=%s err=%v", state, err)
	}
	if _, err := db.Exec("DROP TRIGGER fail_write"); err != nil {
		t.Fatal(err)
	}
	select {
	case second := <-observed:
		if second.err != nil || second.seq != 1 || second.delivery != 2 {
			t.Fatalf("same-message recovery: %+v", second)
		}
	case <-time.After(7 * time.Second):
		info, err := bus.JetStream().ConsumerInfo(events.StreamTasks, "tasks_star")
		if err != nil {
			t.Fatal(err)
		}
		t.Fatalf("same message not redelivered: ack floor=%d pending=%d", info.AckFloor.Stream, info.NumAckPending)
	}
	if err := db.QueryRow("SELECT status FROM tasks WHERE id='task-1'").Scan(&state); err != nil || state != "spec_review" {
		t.Fatalf("recovered state=%s err=%v", state, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		info, err := bus.JetStream().ConsumerInfo(events.StreamTasks, "tasks_star")
		if err != nil {
			t.Fatal(err)
		}
		if info.AckFloor.Stream == 1 && info.NumAckPending == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("successful delivery not acknowledged")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Log("same stream sequence 1 redelivered without republish; task spec_review")
}

func TestTaskConsumerJetStreamQuarantine(t *testing.T) {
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
	attempts := make(chan *nats.Msg, 16)
	fail := func(m *nats.Msg) error { attempts <- m; return fmt.Errorf("synthetic persistent handler failure") }
	policy := taskRetryPolicy{attempts: 3, initial: 50 * time.Millisecond, maximum: 100 * time.Millisecond}
	sub, err := subscribeTaskEventsWithPolicy(bus, slog.Default(), policy, fail, fail, fail, fail)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := sub.Drain(); err != nil {
			t.Error(err)
		}
	}()
	if err := bus.Conn().Flush(); err != nil {
		t.Fatal(err)
	}
	valid := []byte(`{"task_id":"fixture"}`)
	inputs := []struct {
		subject string
		payload []byte
		reason  string
	}{
		{events.TaskCreated, valid, "retry_exhausted"},
		{events.TaskCreated, []byte("not-json"), "invalid_event"},
		{"tasks.unknown", valid, "unsupported_subject"},
		{events.TaskUpdated, valid, ""},
	}
	for _, input := range inputs {
		if err := bus.Publish(input.subject, input.payload); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, err := bus.JetStream().StreamInfo(events.StreamTasks)
		if err != nil {
			t.Fatal(err)
		}
		q, err := bus.JetStream().StreamInfo(events.TaskQuarantineStream)
		if err != nil {
			t.Fatal(err)
		}
		if info.State.Msgs == 0 && q.State.Msgs == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("source messages=%d quarantine=%d", info.State.Msgs, q.State.Msgs)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var last *nats.Msg
	for i := 1; i <= 3; i++ {
		select {
		case m := <-attempts:
			md, err := m.Metadata()
			if err != nil || md.Sequence.Stream != 1 || md.NumDelivered != uint64(i) {
				t.Fatalf("attempt %d metadata=%+v err=%v", i, md, err)
			}
			last = m
		default:
			t.Fatal("missing retry")
		}
	}
	select {
	case <-attempts:
		t.Fatal("handler invoked after retry budget or on invalid/passive subject")
	default:
	}
	if err := bus.QuarantineTaskEvent(last, "retry_exhausted"); err != nil {
		t.Fatalf("idempotent quarantine: %v", err)
	}
	q, err := bus.JetStream().StreamInfo(events.TaskQuarantineStream)
	if err != nil || q.State.Msgs != 3 {
		t.Fatalf("quarantine duplicate: %+v %v", q, err)
	}
	records := map[uint64]events.TaskQuarantineRecord{}
	for i := q.State.FirstSeq; i <= q.State.LastSeq; i++ {
		raw, err := bus.JetStream().GetMsg(events.TaskQuarantineStream, i)
		if err != nil {
			t.Fatal(err)
		}
		var r events.TaskQuarantineRecord
		if err := json.Unmarshal(raw.Data, &r); err != nil {
			t.Fatal(err)
		}
		records[r.Sequence] = r
	}
	for i, input := range inputs[:3] {
		r := records[uint64(i+1)]
		if r.Stream != events.StreamTasks || r.Consumer != "tasks_star" || r.Subject != input.subject || r.Reason != input.reason || string(r.Payload) != string(input.payload) {
			t.Fatalf("bad disposition: %+v", r)
		}
	}
	// Loss of quarantine storage must not authorize acknowledgement. The
	// isolated broker deliberately removes only this test-owned stream.
	if err := bus.JetStream().DeleteStream(events.TaskQuarantineStream); err != nil {
		t.Fatal(err)
	}
	if err := bus.Publish(events.TaskCreated, []byte("invalid-again")); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for {
		info, err := bus.JetStream().ConsumerInfo(events.StreamTasks, "tasks_star")
		if err != nil {
			t.Fatal(err)
		}
		if info.NumAckPending == 1 && info.AckFloor.Stream == 4 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("unavailable quarantine lost message: %+v", info)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := bus.PrepareTaskQuarantine(); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for {
		info, err := bus.JetStream().StreamInfo(events.StreamTasks)
		if err != nil {
			t.Fatal(err)
		}
		q, err := bus.JetStream().StreamInfo(events.TaskQuarantineStream)
		if err != nil {
			t.Fatal(err)
		}
		if info.State.Msgs == 0 && q.State.Msgs == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("retained poison event not recovered")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Log("3 handler attempts; original malformed/unsupported payloads retained; repeat disposition idempotent; quarantine outage did not acknowledge source")
}
