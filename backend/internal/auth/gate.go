package auth

import (
	"context"
	"sync"
)

// The waiting order for the one hash (ADR 0012 N6): L4, L1, L3, L2, so a
// signed-in owner waits for at most one foreign hash.
const (
	prioSession = iota
	prioKnown
	prioLoopback
	prioUnknown
	prioSetup
	prioCount
)

type prioKey struct{}

// withPriority marks the hashes made with ctx as belonging to a lane.
func withPriority(ctx context.Context, p int) context.Context {
	return context.WithValue(ctx, prioKey{}, p)
}

func priorityOf(ctx context.Context) int {
	if p, ok := ctx.Value(prioKey{}).(int); ok && p >= 0 && p < prioCount {
		return p
	}
	return prioUnknown // an unmarked caller waits like the lowest sign-in lane
}

// gate lets one hash run at a time and hands the turn to the waiter of the
// best lane; waiters of one lane go in order of arrival.
type gate struct {
	mu      sync.Mutex
	busy    bool
	waiters [prioCount][]chan struct{}
}

func newGate() *gate { return &gate{} }

func (g *gate) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	g.mu.Lock()
	if !g.busy {
		g.busy = true
		g.mu.Unlock()
		return nil
	}
	p := priorityOf(ctx)
	ch := make(chan struct{})
	g.waiters[p] = append(g.waiters[p], ch)
	g.mu.Unlock()
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		g.mu.Lock()
		for i, w := range g.waiters[p] {
			if w == ch {
				g.waiters[p] = append(g.waiters[p][:i], g.waiters[p][i+1:]...)
				g.mu.Unlock()
				return ctx.Err()
			}
		}
		g.mu.Unlock()
		// The turn was handed over at the same moment: pass it on.
		g.release()
		return ctx.Err()
	}
}

func (g *gate) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for p := range g.waiters {
		if len(g.waiters[p]) > 0 {
			ch := g.waiters[p][0]
			g.waiters[p] = g.waiters[p][1:]
			close(ch) // busy stays true: the turn passes on
			return
		}
	}
	g.busy = false
}
