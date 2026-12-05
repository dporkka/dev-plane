package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/ai-dev-control-plane/events"
	"github.com/nats-io/nats.go"
)

type taskSubscriber interface {
	SubscribeManual(string, nats.MsgHandler) (*nats.Subscription, error)
	PrepareTaskQuarantine() error
	QuarantineTaskEvent(*nats.Msg, string) error
}

type taskRetryPolicy struct {
	attempts         uint64
	initial, maximum time.Duration
}

var defaultTaskRetryPolicy = taskRetryPolicy{attempts: 5, initial: 2 * time.Second, maximum: 60 * time.Second}

func (p taskRetryPolicy) delay(delivery uint64) time.Duration {
	d := p.initial
	for i := uint64(1); i < delivery && d < p.maximum; i++ {
		if d > p.maximum/2 {
			return p.maximum
		}
		d *= 2
	}
	if d > p.maximum {
		return p.maximum
	}
	return d
}

// One durable task consumer owns the wildcard. Keep existing handlers'
// explicit success acknowledgements; failed handlers are never auto-ACKed.
func subscribeTaskEvents(bus taskSubscriber, logger *slog.Logger, created, approved, completed, failed func(*nats.Msg) error) (*nats.Subscription, error) {
	return subscribeTaskEventsWithPolicy(bus, logger, defaultTaskRetryPolicy, created, approved, completed, failed)
}

func subscribeTaskEventsWithPolicy(bus taskSubscriber, logger *slog.Logger, policy taskRetryPolicy, created, approved, completed, failed func(*nats.Msg) error) (*nats.Subscription, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if err := bus.PrepareTaskQuarantine(); err != nil {
		return nil, err
	}
	return bus.SubscribeManual("tasks.*", func(msg *nats.Msg) {
		md, err := msg.Metadata()
		delivery := uint64(1)
		if err == nil {
			delivery = md.NumDelivered
		}
		retry := func() {
			if err := msg.NakWithDelay(policy.delay(delivery)); err != nil {
				logger.Error("task event retry acknowledgement failed", "subject", msg.Subject, "error", err)
			}
		}
		quarantine := func(reason string) {
			if err := bus.QuarantineTaskEvent(msg, reason); err != nil {
				logger.Error("task event quarantine unavailable; retaining source", "subject", msg.Subject, "reason", reason, "error", err)
				retry()
				return
			}
			if err := msg.AckSync(); err != nil {
				logger.Error("quarantined task acknowledgement uncertain", "subject", msg.Subject, "error", err)
			}
		}
		var handle func(*nats.Msg) error
		passive := false
		switch msg.Subject {
		case events.TaskCreated:
			handle = created
		case events.TaskApproved:
			handle = approved
		case events.TaskCompleted:
			handle = completed
		case events.TaskFailed:
			handle = failed
		case events.TaskUpdated, events.TaskStarted, events.TaskCancelled:
			passive = true
		default:
			quarantine("unsupported_subject")
			return
		}
		var event events.TaskEvent
		if json.Unmarshal(msg.Data, &event) != nil || strings.TrimSpace(event.TaskID) == "" {
			quarantine("invalid_event")
			return
		}
		if passive {
			if err := msg.AckSync(); err != nil {
				logger.Error("passive task acknowledgement uncertain", "subject", msg.Subject, "error", err)
			}
			return
		}
		if delivery > policy.attempts {
			quarantine("retry_exhausted")
			return
		}
		if handle == nil {
			quarantine("unsupported_subject")
			return
		}
		if err := handle(msg); err != nil {
			// Controlled shutdown is not a poison disposition. Leave the
			// message unacknowledged for the freshly verified worker.
			if msg.Subject == events.TaskApproved && errors.Is(err, context.Canceled) {
				logger.Info("task event interrupted; retaining source", "subject", msg.Subject)
				return
			}

			logger.Error("failed to handle task event", "subject", msg.Subject, "delivery", delivery, "error", err)
			if delivery >= policy.attempts {
				quarantine("retry_exhausted")
				return
			}
			retry()
		}
	})
}
