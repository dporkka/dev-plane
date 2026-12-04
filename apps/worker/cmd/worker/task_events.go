package main

import (
	"log/slog"

	"github.com/ai-dev-control-plane/events"
	"github.com/nats-io/nats.go"
)

type taskSubscriber interface {
	Subscribe(string, nats.MsgHandler) (*nats.Subscription, error)
}

// One durable task consumer owns the wildcard. Separate notification
// consumers would overlap that filter on the TASKS work-queue stream.
func subscribeTaskEvents(bus taskSubscriber, logger *slog.Logger, created, approved, completed, failed func(*nats.Msg) error) (*nats.Subscription, error) {
	if logger == nil {
		logger = slog.Default()
	}
	return bus.Subscribe("tasks.*", func(msg *nats.Msg) {
		var handle func(*nats.Msg) error
		switch msg.Subject {
		case events.TaskCreated:
			handle = created
		case events.TaskApproved:
			handle = approved
		case events.TaskCompleted:
			handle = completed
		case events.TaskFailed:
			handle = failed
		default:
			return
		}
		if err := handle(msg); err != nil {
			logger.Error("failed to handle task event", "subject", msg.Subject, "error", err)
		}
	})
}
