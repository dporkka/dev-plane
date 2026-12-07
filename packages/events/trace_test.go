package events

import (
	"context"
	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"os"
	"testing"
	"time"

	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

func TestTracedMessageCarriesOnlyValidatedTraceContext(t *testing.T) {
	ctx := propagation.TraceContext{}.Extract(context.Background(), propagation.MapCarrier{"traceparent": "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", "tracestate": "example=opaque"})
	member, _ := baggage.NewMember("internal", "private")
	bag, _ := baggage.New(member)
	ctx = baggage.ContextWithBaggage(ctx, bag)
	msg := newTracedMessage(ctx, "runs.triggered", []byte("original"))
	if msg.Subject != "runs.triggered" || string(msg.Data) != "original" || msg.Header.Get("baggage") != "" || len(msg.Header) != 2 {
		t.Fatalf("unexpected broker message: %v", msg)
	}
	parsed := propagation.TraceContext{}.Extract(context.Background(), traceCarrier(msg.Header))
	if !trace.SpanContextFromContext(ctx).Equal(trace.SpanContextFromContext(parsed)) {
		t.Fatal("trace correlation changed in transit")
	}
	msg.Header["Traceparent"] = []string{"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"}
	ambiguous := propagation.TraceContext{}.Extract(context.Background(), traceCarrier(msg.Header))
	if trace.SpanContextFromContext(ambiguous).IsValid() {
		t.Fatal("ambiguous trace header accepted")
	}
}

func TestJetStreamPreservesTraceAndAddsQueueAge(t *testing.T) {
	url := os.Getenv("DEV_PLANE_DISPOSABLE_TEST_NATS_URL")
	if url == "" {
		t.Skip("requires a dedicated disposable JetStream server")
	}
	bus, err := New(url)
	if err != nil {
		t.Fatal(err)
	}
	defer bus.Close()
	if err := bus.CreateStreams(); err != nil {
		t.Fatal(err)
	}
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	original := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(original); _ = provider.Shutdown(context.Background()) })
	ctx, parent := provider.Tracer("fixture").Start(context.Background(), "approval-fixture")
	defer parent.End()
	if err := PublishWithContext(ctx, bus, RunTriggered, []byte("fixture-payload")); err != nil {
		t.Fatal(err)
	}
	observed := make(chan string, 1)
	sub, err := bus.Subscribe(RunTriggered, func(msg *nats.Msg) {
		child, span := StartConsumer(context.Background(), msg, "fixture.consumer")
		EndStage(span, nil)
		_ = msg.Ack()
		observed <- trace.SpanContextFromContext(child).TraceID().String()
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Unsubscribe()
	select {
	case id := <-observed:
		if id != parent.SpanContext().TraceID().String() {
			t.Fatalf("trace ID was lost through JetStream: %s", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no JetStream delivery")
	}
	for _, span := range recorder.Ended() {
		if span.Name() == "fixture.consumer" {
			if span.Parent().SpanID() != parent.SpanContext().SpanID() {
				t.Fatal("JetStream parent span was lost")
			}
			for _, a := range span.Attributes() {
				if a.Key == "devplane.queue.age_ms" && a.Value.AsFloat64() >= 0 {
					return
				}
			}
		}
	}
	t.Fatal("consumer span did not include broker queue age")
}
