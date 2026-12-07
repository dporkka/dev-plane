package events

import (
	"context"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const traceScope = "github.com/ai-dev-control-plane/events"

// PublishWithContext preserves existing publishers that only implement Publish.
func PublishWithContext(ctx context.Context, publisher interface{ Publish(string, []byte) error }, subject string, data []byte) error {
	if contextual, ok := publisher.(interface {
		PublishContext(context.Context, string, []byte) error
	}); ok {
		return contextual.PublishContext(ctx, subject, data)
	}
	return publisher.Publish(subject, data)
}

func traceCarrier(header nats.Header) propagation.MapCarrier {
	carrier := propagation.MapCarrier{}
	for _, key := range []string{"traceparent", "tracestate"} {
		var values []string
		for k, v := range header {
			if strings.EqualFold(k, key) {
				values = append(values, v...)
			}
		}
		if len(values) == 1 {
			carrier.Set(key, values[0])
		}
	}
	return carrier
}

func newTracedMessage(ctx context.Context, subject string, data []byte) *nats.Msg {
	msg := nats.NewMsg(subject)
	msg.Data = data
	carrier := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	for key, value := range carrier {
		msg.Header.Set(key, value)
	}
	return msg
}

// StartConsumer records queue delay from broker delivery metadata, not from
// timestamps supplied by a producer. Trace headers are never authorization.
func StartConsumer(ctx context.Context, msg *nats.Msg, name string) (context.Context, trace.Span) {
	var attrs []attribute.KeyValue
	if msg != nil {
		ctx = propagation.TraceContext{}.Extract(ctx, traceCarrier(msg.Header))
		if md, err := msg.Metadata(); err == nil && !md.Timestamp.IsZero() {
			if delay := time.Since(md.Timestamp); delay >= 0 {
				attrs = append(attrs, attribute.Float64("devplane.queue.age_ms", float64(delay)/float64(time.Millisecond)))
			}
		}
	}
	return otel.Tracer(traceScope).Start(ctx, name, trace.WithSpanKind(trace.SpanKindConsumer), trace.WithAttributes(attrs...))
}

func StartStage(ctx context.Context, name string) (context.Context, trace.Span) {
	return otel.Tracer(traceScope).Start(ctx, name)
}

// EndStage records a bounded status without attaching raw errors or payloads.
func EndStage(span trace.Span, err error) {
	if err != nil {
		span.SetStatus(codes.Error, "operation failed")
	}
	span.End()
}
