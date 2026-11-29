package oauth

import (
	"context"
	"sync"
	"time"
)

type refreshFlights[T any] struct {
	mu    sync.Mutex
	calls map[refreshRecord]*refreshCall[T]
}

type refreshCall[T any] struct {
	done   chan struct{}
	result T
	err    error
}

// Only the leader receives a finish function. It must defer completion so a
// panicking provider both wakes the waiters and frees the key for the next call.
func (g *refreshFlights[T]) join(key refreshRecord) (*refreshCall[T], func(T, error)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if call := g.calls[key]; call != nil {
		return call, nil
	}
	if g.calls == nil {
		g.calls = make(map[refreshRecord]*refreshCall[T])
	}
	call := &refreshCall[T]{done: make(chan struct{})}
	g.calls[key] = call
	return call, func(value T, err error) {
		g.mu.Lock()
		defer g.mu.Unlock()
		call.result, call.err = value, err
		delete(g.calls, key)
		close(call.done)
	}
}

func (call *refreshCall[T]) wait(ctx context.Context) (T, error) {
	select {
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	case <-call.done:
		return call.result, call.err
	}
}

func detachedRefreshContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
}
