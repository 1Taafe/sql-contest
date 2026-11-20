package sandbox

import (
	"context"
	"errors"
	"testing"
	"time"
)

// acquireLater starts acquire in the background; the result arrives on the channel.
func acquireLater(g *gate, ctx context.Context, wait time.Duration) chan error {
	ch := make(chan error, 1)
	go func() { ch <- g.acquire(ctx, wait) }()
	return ch
}

func waiting(g *gate) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.waiters.Len()
}

func running(g *gate) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cur
}

// untilWaiting waits until n acquire calls are queued.
func untilWaiting(t *testing.T, g *gate, n int) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); waiting(g) != n; {
		if time.Now().After(deadline) {
			t.Fatalf("%d waiters, want %d", waiting(g), n)
		}
		time.Sleep(time.Millisecond)
	}
}

func expect(t *testing.T, ch chan error, want error) {
	t.Helper()
	select {
	case err := <-ch:
		if !errors.Is(err, want) && err != want {
			t.Fatalf("acquire: %v, want %v", err, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("acquire still waits, want %v", want)
	}
}

func TestGateGrowsAndShrinks(t *testing.T) {
	ctx := context.Background()
	g := newGate(2)
	for i := 0; i < 2; i++ {
		if err := g.acquire(ctx, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	third := acquireLater(g, ctx, 10*time.Second)
	untilWaiting(t, g, 1)
	// More places: the waiter gets one at once.
	g.resize(3)
	expect(t, third, nil)

	// Fewer places than running queries: they finish, new ones wait until
	// fewer than the new size run.
	g.resize(1)
	fourth := acquireLater(g, ctx, 10*time.Second)
	untilWaiting(t, g, 1)
	g.release()
	g.release()
	if waiting(g) != 1 {
		t.Fatal("a query got a place while as many as allowed ran")
	}
	g.release()
	expect(t, fourth, nil)
	if g.capacity() != 1 || running(g) != 1 {
		t.Fatalf("size %d, running %d", g.capacity(), running(g))
	}
}

func TestGateGivesUp(t *testing.T) {
	g := newGate(1)
	if err := g.acquire(context.Background(), time.Second); err != nil {
		t.Fatal(err)
	}
	expect(t, acquireLater(g, context.Background(), 20*time.Millisecond), ErrBusy)
	ctx, cancel := context.WithCancel(context.Background())
	canceled := acquireLater(g, ctx, 10*time.Second)
	untilWaiting(t, g, 1)
	cancel()
	expect(t, canceled, context.Canceled)
	// Nobody who gave up holds a place: the next one gets it after a release.
	next := acquireLater(g, context.Background(), 10*time.Second)
	untilWaiting(t, g, 1)
	g.release()
	expect(t, next, nil)
	if running(g) != 1 || waiting(g) != 0 {
		t.Fatalf("running %d, waiting %d", running(g), waiting(g))
	}
}

func TestGateKeepsOrder(t *testing.T) {
	ctx := context.Background()
	g := newGate(1)
	if err := g.acquire(ctx, time.Second); err != nil {
		t.Fatal(err)
	}
	first := acquireLater(g, ctx, 10*time.Second)
	untilWaiting(t, g, 1)
	second := acquireLater(g, ctx, 10*time.Second)
	untilWaiting(t, g, 2)
	g.release()
	expect(t, first, nil)
	select {
	case <-second:
		t.Fatal("the second waiter went before the first")
	case <-time.After(20 * time.Millisecond):
	}
	g.release()
	expect(t, second, nil)
}
