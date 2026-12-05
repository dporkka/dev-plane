package main

import (
	"context"
	"sync"

	"github.com/nats-io/nats.go"
)

// approvalSettlement prevents new claims during shutdown and keeps the
// database and runtime alive until active approval handlers finish cleanup.
type approvalSettlement struct {
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	stopping bool
	active   sync.WaitGroup
}

func newApprovalSettlement(parent context.Context) *approvalSettlement {
	ctx, cancel := context.WithCancel(parent)
	return &approvalSettlement{ctx: ctx, cancel: cancel}
}

func (g *approvalSettlement) wrap(handle func(context.Context, *nats.Msg) error) func(*nats.Msg) error {
	return func(msg *nats.Msg) error {
		g.mu.Lock()
		if g.stopping || g.ctx.Err() != nil {
			g.mu.Unlock()
			return context.Canceled
		}
		g.active.Add(1)
		g.mu.Unlock()
		defer g.active.Done()
		return handle(g.ctx, msg)
	}
}

func (g *approvalSettlement) stopAndWait() {
	g.mu.Lock()
	g.stopping = true
	g.cancel()
	g.mu.Unlock()
	g.active.Wait()
}
