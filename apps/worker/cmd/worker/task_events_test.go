package main

import (
	"errors"
	"github.com/ai-dev-control-plane/events"
	"github.com/nats-io/nats.go"
	"testing"
)

type recordingTaskSubscriber struct {
	subjects []string
	handler  nats.MsgHandler
}

func (s *recordingTaskSubscriber) SubscribeManual(subject string, handler nats.MsgHandler) (*nats.Subscription, error) {
	s.subjects = append(s.subjects, subject)
	s.handler = handler
	return &nats.Subscription{}, nil
}
func TestTaskConsumerRoutesAllLifecycleEventsOnce(t *testing.T) {
	s := &recordingTaskSubscriber{}
	seen := map[string]int{}
	callback := func(expected string) func(*nats.Msg) error {
		return func(m *nats.Msg) error {
			if m.Subject != expected {
				t.Fatalf("wrong route: %s -> %s", m.Subject, expected)
			}
			seen[expected]++
			return nil
		}
	}
	_, err := subscribeTaskEvents(s, nil, callback(events.TaskCreated), callback(events.TaskApproved), callback(events.TaskCompleted), callback(events.TaskFailed))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.subjects) != 1 || s.subjects[0] != "tasks.*" {
		t.Fatal(s.subjects)
	}
	for _, subject := range []string{events.TaskCreated, events.TaskApproved, events.TaskCompleted, events.TaskFailed, events.TaskUpdated} {
		s.handler(&nats.Msg{Subject: subject, Data: []byte(`{"task_id":"fixture"}`)})
	}
	for _, subject := range []string{events.TaskCreated, events.TaskApproved, events.TaskCompleted, events.TaskFailed} {
		if seen[subject] != 1 {
			t.Fatal(seen)
		}
	}
	if len(seen) != 4 {
		t.Fatal(seen)
	}
}
func TestTaskConsumerSubscribeError(t *testing.T) {
	s := failingTaskSubscriber{}
	_, err := subscribeTaskEvents(s, nil, nil, nil, nil, nil)
	if err == nil || err.Error() != "fixture subscribe failure" {
		t.Fatal(err)
	}
}

type failingTaskSubscriber struct{}

func (failingTaskSubscriber) SubscribeManual(string, nats.MsgHandler) (*nats.Subscription, error) {
	return nil, errors.New("fixture subscribe failure")
}

func (*recordingTaskSubscriber) PrepareTaskQuarantine() error                { return nil }
func (*recordingTaskSubscriber) QuarantineTaskEvent(*nats.Msg, string) error { return nil }
func (failingTaskSubscriber) PrepareTaskQuarantine() error                   { return nil }
func (failingTaskSubscriber) QuarantineTaskEvent(*nats.Msg, string) error    { return nil }
