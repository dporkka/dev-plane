package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
)

func TestApprovalSettlementCancelsWaitsAndRejectsNewClaims(t *testing.T) {
	g := newApprovalSettlement(context.Background())
	entered, cleanup, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	run := g.wrap(func(ctx context.Context, _ *nats.Msg) error {
		close(entered)
		<-ctx.Done()
		<-cleanup
		close(finished)
		return ctx.Err()
	})
	done := make(chan error, 1)
	go func() { done <- run(&nats.Msg{}) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("handler not entered")
	}
	stopped := make(chan struct{})
	go func() { g.stopAndWait(); close(stopped) }()
	select {
	case <-g.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("not canceled")
	}
	select {
	case <-stopped:
		t.Fatal("shutdown returned before cleanup")
	default:
	}
	if err := run(&nats.Msg{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("new approval not rejected: %v", err)
	}
	close(cleanup)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("shutdown failed to settle")
	}
	select {
	case <-finished:
	default:
		t.Fatal("cleanup not finished")
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
