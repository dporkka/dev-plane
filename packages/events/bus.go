package events

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
)

// Stream names used across the system.
const (
	StreamTasks      = "TASKS"
	StreamAgents     = "AGENTS"
	StreamRuns       = "RUNS"
	StreamWebhooks   = "WEBHOOKS"
	StreamAudit      = "AUDIT"
	StreamWorkspaces = "WORKSPACES"
)

// Bus wraps a NATS connection and JetStream context to provide
// typed stream management, publishing, and subscription.
type Bus struct {
	nc      *nats.Conn
	js      nats.JetStreamContext
	streams map[string]nats.StreamConfig
	mu      sync.RWMutex
}

// New connects to NATS at the given URL and creates a JetStream context.
func New(url string) (*Bus, error) {
	nc, err := nats.Connect(url)
	if err != nil {
		return nil, fmt.Errorf("connect to NATS: %w", err)
	}
	js, err := nc.JetStream()
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("create jetstream context: %w", err)
	}
	return &Bus{
		nc:      nc,
		js:      js,
		streams: make(map[string]nats.StreamConfig),
	}, nil
}

// DefaultStreamConfigs returns the JetStream streams required by the platform.
func DefaultStreamConfigs() []nats.StreamConfig {
	return []nats.StreamConfig{
		{
			Name:      StreamTasks,
			Subjects:  []string{"tasks.*"},
			Storage:   nats.FileStorage,
			Retention: nats.WorkQueuePolicy,
		},
		{
			Name:      StreamAgents,
			Subjects:  []string{"agents.>"},
			Storage:   nats.FileStorage,
			Retention: nats.WorkQueuePolicy,
		},
		{
			Name:      StreamRuns,
			Subjects:  []string{"runs.*", "review.*", "approval.*", "pr.*"},
			Storage:   nats.FileStorage,
			Retention: nats.WorkQueuePolicy,
		},
		{
			Name:      StreamWebhooks,
			Subjects:  []string{"webhooks.*"},
			Storage:   nats.FileStorage,
			Retention: nats.WorkQueuePolicy,
		},
		{
			Name:      StreamAudit,
			Subjects:  []string{"audit.>"},
			Storage:   nats.FileStorage,
			Retention: nats.WorkQueuePolicy,
		},
		{
			Name:       StreamWorkspaces,
			Subjects:   []string{"workspaces.>"},
			Storage:    nats.FileStorage,
			Retention:  nats.LimitsPolicy,
			MaxAge:     30 * 24 * time.Hour,
			MaxMsgSize: MaxWorkspaceEventBytes,
		},
	}
}

func coreStreamConfigs() []nats.StreamConfig {
	var configs []nats.StreamConfig
	for _, cfg := range DefaultStreamConfigs() {
		if cfg.Name != StreamWorkspaces {
			configs = append(configs, cfg)
		}
	}
	return configs
}

// CreateStreams idempotently creates the established core JetStream streams.
// Workspace events are provisioned separately so a workspace-stream permission
// or configuration error cannot disable task, agent, audit or webhook events.
func (b *Bus) CreateStreams() error {
	for _, cfg := range coreStreamConfigs() {
		if err := b.ensureStream(cfg); err != nil {
			return err
		}
	}
	return nil
}

// CreateWorkspaceStream provisions the optional tenant-scoped workspace stream.
// Callers should handle errors independently from CreateStreams.
func (b *Bus) CreateWorkspaceStream() error {
	for _, cfg := range DefaultStreamConfigs() {
		if cfg.Name == StreamWorkspaces {
			return b.ensureStream(cfg)
		}
	}
	return fmt.Errorf("workspace stream configuration is missing")
}

func (b *Bus) ensureStream(cfg nats.StreamConfig) error {
	_, err := b.js.AddStream(&cfg)
	if err != nil {
		// Preserve core stream behavior. The optional workspace stream is
		// owned by this package, so upgrade its size/retention limits in place
		// when an earlier version already created it.
		if strings.Contains(err.Error(), "already in use") || strings.Contains(err.Error(), "stream name already in use") {
			if cfg.Name == StreamWorkspaces {
				if err := b.upgradeWorkspaceStream(cfg); err != nil {
					return err
				}
			}
			b.mu.Lock()
			b.streams[cfg.Name] = cfg
			b.mu.Unlock()
			return nil
		}
		return fmt.Errorf("create stream %q: %w", cfg.Name, err)
	}
	b.mu.Lock()
	b.streams[cfg.Name] = cfg
	b.mu.Unlock()
	return nil
}

func (b *Bus) upgradeWorkspaceStream(desired nats.StreamConfig) error {
	info, err := b.js.StreamInfo(StreamWorkspaces)
	if err != nil {
		return fmt.Errorf("inspect existing workspace stream: %w", err)
	}
	current := info.Config
	if len(current.Subjects) != 1 || current.Subjects[0] != "workspaces.>" || current.Storage != nats.FileStorage || current.Retention != nats.LimitsPolicy {
		return fmt.Errorf("existing WORKSPACES stream has unexpected subjects, storage or retention; refusing automatic reconfiguration")
	}
	updated := current
	updated.MaxAge = desired.MaxAge
	updated.MaxMsgSize = desired.MaxMsgSize
	if updated.MaxAge != current.MaxAge || updated.MaxMsgSize != current.MaxMsgSize {
		if _, err := b.js.UpdateStream(&updated); err != nil {
			return fmt.Errorf("upgrade existing workspace stream limits: %w", err)
		}
	}
	return nil
}

// PublishWorkspaceEvent validates and publishes a tenant-scoped workspace lifecycle observation.
func (b *Bus) PublishWorkspaceEvent(event WorkspaceEvent) error {
	if err := event.Validate(); err != nil {
		return fmt.Errorf("validate workspace event: %w", err)
	}
	subject, err := WorkspaceCreatedSubject(event.OrganizationID)
	if event.Action == "closed" {
		subject, err = WorkspaceClosedSubject(event.OrganizationID)
	}
	if err != nil {
		return fmt.Errorf("derive workspace subject: %w", err)
	}
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode workspace event: %w", err)
	}
	_, err = b.js.Publish(subject, data, nats.MsgId(event.EventID))
	if err != nil {
		return fmt.Errorf("publish workspace event to %q: %w", subject, err)
	}
	return nil
}

// PublishWorkspaceAgentState validates and publishes an informational agent-state observation.
// The needs_approval state is never an approval grant or authorization token.
func (b *Bus) PublishWorkspaceAgentState(event WorkspaceAgentStateEvent) error {
	if err := event.Validate(); err != nil {
		return fmt.Errorf("validate workspace agent event: %w", err)
	}
	subject, err := WorkspaceAgentStateSubject(event.OrganizationID)
	if err != nil {
		return fmt.Errorf("derive workspace agent subject: %w", err)
	}
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode workspace agent event: %w", err)
	}
	_, err = b.js.Publish(subject, data, nats.MsgId(event.EventID))
	if err != nil {
		return fmt.Errorf("publish workspace agent event to %q: %w", subject, err)
	}
	return nil
}

// Publish sends a message to the given JetStream subject.
func (b *Bus) Publish(subject string, data []byte) error {
	_, err := b.js.Publish(subject, data)
	if err != nil {
		return fmt.Errorf("publish to %q: %w", subject, err)
	}
	return nil
}

// Subscribe creates a durable subscription on the given subject.
func (b *Bus) Subscribe(subject string, handler nats.MsgHandler) (*nats.Subscription, error) {
	// Use subject as durable name (sanitized for NATS naming rules)
	durableName := strings.NewReplacer(".", "_", "*", "star", ">", "all").Replace(subject)
	sub, err := b.js.Subscribe(subject, handler, nats.Durable(durableName))
	if err != nil {
		return nil, fmt.Errorf("subscribe to %q: %w", subject, err)
	}
	return sub, nil
}

// SubscribeQueue creates a queue-subscription for load-balanced consumers.
func (b *Bus) SubscribeQueue(subject, queue string, handler nats.MsgHandler) (*nats.Subscription, error) {
	sub, err := b.js.QueueSubscribe(subject, queue, handler, nats.Durable(queue+"-worker"))
	if err != nil {
		return nil, fmt.Errorf("queue subscribe to %q on %q: %w", subject, queue, err)
	}
	return sub, nil
}

// GetStreamInfo returns information about a stream by name.
func (b *Bus) GetStreamInfo(name string) (*nats.StreamInfo, error) {
	return b.js.StreamInfo(name)
}

// Conn returns the underlying NATS connection (for advanced use).
func (b *Bus) Conn() *nats.Conn {
	return b.nc
}

// JetStream returns the underlying JetStream context (for advanced use).
func (b *Bus) JetStream() nats.JetStreamContext {
	return b.js
}

// Close drains and closes the NATS connection.
func (b *Bus) Close() error {
	b.nc.Close()
	return nil
}
