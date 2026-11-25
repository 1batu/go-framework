package scope

import (
	"context"
	"errors"
	"sync"
)

type unitKey struct{}

// A unit is the values that one unit of work remembers, by key.
type unit struct {
	mu     sync.Mutex
	values map[any]*memo
}

// A memo is one remembered value. done closes once value and err are set,
// or once forgotten is, when the call that computed them stopped without a
// result to keep.
type memo struct {
	done      chan struct{}
	value     any
	err       error
	forgotten bool
}

// Once returns what compute returns for key, calling compute only for the
// first call in ctx's unit of work. Calls at the same time wait for the
// first, and a waiter whose ctx ends returns its error without stopping the
// first. A compute that panics, or that fails because its own ctx ended, is
// forgotten, so the next call computes the value again. Once panics, naming
// function, when ctx carries no unit of work.
func Once(ctx context.Context, function string, key any, compute func() (any, error)) (any, error) {
	u, ok := ctx.Value(unitKey{}).(*unit)
	if !ok {
		missing(function)
	}

	for {
		u.mu.Lock()
		m, found := u.values[key]
		if !found {
			m = &memo{done: make(chan struct{})}
			if u.values == nil {
				u.values = map[any]*memo{}
			}
			u.values[key] = m
		}
		u.mu.Unlock()

		if !found {
			u.compute(ctx, key, m, compute)

			return m.value, m.err
		}
		select {
		case <-m.done:
			if !m.forgotten {
				return m.value, m.err
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (u *unit) compute(ctx context.Context, key any, m *memo, compute func() (any, error)) {
	finished := false
	defer func() {
		stopped := ctx.Err() != nil && (errors.Is(m.err, context.Canceled) || errors.Is(m.err, context.DeadlineExceeded))
		if !finished || stopped {
			u.mu.Lock()
			delete(u.values, key)
			m.forgotten = true
			u.mu.Unlock()
		}
		close(m.done)
	}()

	m.value, m.err = compute()
	finished = true
}
