package events

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
)

const TaskQuarantineStream = "TASK_QUARANTINE"
const taskQuarantinePrefix = "quarantine.tasks."
const taskQuarantineMaxBytes = 128 << 20

type TaskQuarantineRecord struct {
	Domain    string    `json:"domain"`
	Consumer  string    `json:"consumer"`
	Stream    string    `json:"stream"`
	Sequence  uint64    `json:"sequence"`
	Subject   string    `json:"subject"`
	Timestamp time.Time `json:"timestamp"`
	Payload   []byte    `json:"payload"`
	Reason    string    `json:"reason"`
}

func taskQuarantineConfig() nats.StreamConfig {
	return nats.StreamConfig{Name: TaskQuarantineStream, Subjects: []string{taskQuarantinePrefix + "*"}, Storage: nats.FileStorage, Retention: nats.LimitsPolicy, Discard: nats.DiscardNew, MaxMsgsPerSubject: 1, DiscardNewPerSubject: true, MaxBytes: taskQuarantineMaxBytes, MaxAge: 0, DenyDelete: true, DenyPurge: true}
}

// PrepareTaskQuarantine creates only the dedicated quarantine stream. It never
// alters a pre-existing stream or durable. Incompatible policy fails closed.
func (b *Bus) PrepareTaskQuarantine() error {
	want := taskQuarantineConfig()
	info, err := b.js.StreamInfo(want.Name)
	if errors.Is(err, nats.ErrStreamNotFound) {
		info, err = b.js.AddStream(&want)
		if err != nil {
			info, err = b.js.StreamInfo(want.Name)
		}
	}
	if err != nil {
		return fmt.Errorf("prepare task quarantine: %w", err)
	}
	return validateTaskQuarantinePolicy(info.Config)
}

func validateTaskQuarantinePolicy(c nats.StreamConfig) error {
	want := taskQuarantineConfig()
	if c.Name != want.Name || len(c.Subjects) != 1 || c.Subjects[0] != want.Subjects[0] || c.Storage != want.Storage || c.Retention != want.Retention || c.Discard != want.Discard || c.MaxMsgsPerSubject != 1 || !c.DiscardNewPerSubject || c.MaxAge != 0 || c.MaxBytes != want.MaxBytes || !c.DenyDelete || !c.DenyPurge || c.AllowRollup || c.NoAck || c.Sealed || c.Mirror != nil || len(c.Sources) != 0 || c.SubjectTransform != nil || c.RePublish != nil {
		return errors.New("incompatible task quarantine stream policy")
	}
	return nil
}

// QuarantineTaskEvent durably stores the original message before the caller
// acknowledges it. A per-message subject is stable across redeliveries,
// including after the broker's ordinary duplicate window. Never ACK on error.
func (b *Bus) QuarantineTaskEvent(msg *nats.Msg, reason string) error {
	if msg == nil {
		return errors.New("missing task event")
	}
	md, err := msg.Metadata()
	if err != nil {
		return fmt.Errorf("task quarantine metadata: %w", err)
	}
	if md.Stream != StreamTasks || md.Consumer != "tasks_star" || md.Sequence.Stream == 0 || !strings.HasPrefix(msg.Subject, "tasks.") {
		return errors.New("unexpected task quarantine identity")
	}
	if b.identity != nil && md.Domain != b.identity.Domain {
		return errors.New("quarantine delivery domain does not match bound broker")
	}
	switch reason {
	case "invalid_event", "unsupported_subject", "retry_exhausted":
	default:
		return errors.New("invalid quarantine reason")
	}
	// Revalidate the existing stream at disposition time. Do not recreate it
	// during an outage or silently accept an unsafe policy change.
	info, err := b.js.StreamInfo(TaskQuarantineStream)
	if err != nil {
		return fmt.Errorf("inspect quarantine policy: %w", err)
	}
	if err := validateTaskQuarantinePolicy(info.Config); err != nil {
		return err
	}
	record := TaskQuarantineRecord{Domain: md.Domain, Consumer: md.Consumer, Stream: md.Stream, Sequence: md.Sequence.Stream, Subject: msg.Subject, Timestamp: md.Timestamp.UTC(), Payload: msg.Data, Reason: reason}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	// Bind identity to source stream/sequence/time and complete payload. The
	// reason is not an identity input so inconsistent dispositions fail closed.
	identity := record
	identity.Reason = ""
	raw, err := json.Marshal(identity)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(raw)
	subject := taskQuarantinePrefix + hex.EncodeToString(digest[:])
	ack, publishErr := b.js.Publish(subject, data, nats.ExpectStream(TaskQuarantineStream))
	if publishErr == nil && (ack == nil || ack.Stream != TaskQuarantineStream) {
		return errors.New("unexpected quarantine publish acknowledgement")
	}
	// A rejected or ambiguous publish may mean the exact record already exists.
	// Require a read-back byte match; a different record is not a disposition.
	stored, readErr := b.js.GetLastMsg(TaskQuarantineStream, subject)
	if readErr != nil {
		return fmt.Errorf("quarantine record not verified: %w", errors.Join(publishErr, readErr))
	}
	if stored.Subject != subject || !bytes.Equal(stored.Data, data) {
		return errors.New("quarantine record identity mismatch")
	}
	return nil
}
