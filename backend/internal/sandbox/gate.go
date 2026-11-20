package sandbox

import (
	"container/list"
	"context"
	"sync"
	"time"
)

// MaxConnsLimit is the most queries an administrator may let run at once in
// one DBMS. The PostgreSQL reader pool is sized for it in advance: a pgx pool
// cannot grow, and connections are opened only when queries need them.
const MaxConnsLimit = 64

// gate limits the queries running at once in one DBMS. Unlike a buffered
// channel, its capacity can change while queries run: when it shrinks, the
// running queries finish and new ones wait until fewer run than allowed.
// Waiters get places in the order they came.
type gate struct {
	mu      sync.Mutex
	size    int
	cur     int
	waiters list.List // of chan struct{}, closed when the waiter gets a place
}

func newGate(size int) *gate { return &gate{size: size} }

// acquire takes a place, waiting at most wait: ErrBusy after that, the error
// of the context if it ends first.
func (g *gate) acquire(ctx context.Context, wait time.Duration) error {
	g.mu.Lock()
	if g.cur < g.size && g.waiters.Len() == 0 {
		g.cur++
		g.mu.Unlock()
		return nil
	}
	ready := make(chan struct{})
	elem := g.waiters.PushBack(ready)
	g.mu.Unlock()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	var err error
	select {
	case <-ready:
		return nil
	case <-timer.C:
		err = ErrBusy
	case <-ctx.Done():
		err = ctx.Err()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	select {
	case <-ready:
		// The place came while giving up: pass it on.
		g.cur--
	default:
		g.waiters.Remove(elem)
	}
	g.grant()
	return err
}

func (g *gate) release() {
	g.mu.Lock()
	g.cur--
	g.grant()
	g.mu.Unlock()
}

// resize changes the number of places; waiters get the new ones at once.
func (g *gate) resize(size int) {
	g.mu.Lock()
	g.size = size
	g.grant()
	g.mu.Unlock()
}

func (g *gate) capacity() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.size
}

// grant gives free places to the waiters in order; g.mu is held.
func (g *gate) grant() {
	for g.cur < g.size {
		front := g.waiters.Front()
		if front == nil {
			return
		}
		g.waiters.Remove(front)
		g.cur++
		close(front.Value.(chan struct{}))
	}
}
