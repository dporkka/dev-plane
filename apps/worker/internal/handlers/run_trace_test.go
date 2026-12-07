package handlers

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

type tracedExecutor func(context.Context, string) error

func (f tracedExecutor) ExecuteRun(ctx context.Context, id string) error { return f(ctx, id) }

func TestRunDispatchContinuesBrokerTrace(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	original := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(original); _ = provider.Shutdown(context.Background()) })
	const traceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	const parentID = "00f067aa0ba902b7"
	var observed trace.SpanContext
	h := NewRunHandler(nil, slog.New(slog.NewTextHandler(io.Discard, nil)), nil).WithRunExecutor(tracedExecutor(func(ctx context.Context, id string) error { observed = trace.SpanContextFromContext(ctx); return nil }))
	msg := nats.NewMsg("runs.triggered")
	msg.Header.Set("traceparent", "00-"+traceID+"-"+parentID+"-01")
	msg.Data = []byte(`{"run_id":"fixture"}`)
	if err := h.HandleRunTriggered(msg); err != nil {
		t.Fatal(err)
	}
	if !observed.IsValid() || observed.TraceID().String() != traceID {
		t.Errorf("executor did not continue broker trace: %v", observed)
	}
	var found bool
	for _, s := range recorder.Ended() {
		if s.Name() == "devplane.run.consume" && s.Parent().SpanID().String() == parentID {
			found = true
		}
	}
	if !found {
		t.Fatal("run consumer span did not preserve the remote parent")
	}
}
