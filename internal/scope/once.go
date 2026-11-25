package scope

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

type unitKey struct{}

// computingKey carries the keys whose values the calls that led to ctx are
// computing, innermost first.
type computingKey struct{}

// A computing is one key whose value is being computed, and the key whose
// computation called it.
type computing struct {
	key    any
	parent *computing
}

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
// forgotten, so the next call computes the value again. compute receives
// ctx with key marked as computing, so it passes that ctx on. Once panics,
// naming function, when ctx carries no unit of work, and when computing
// key needs key's own value, which would wait for itself forever.
func Once(ctx context.Context, function string, key any, compute func(ctx context.Context) (any, error)) (any, error) {
	u, ok := ctx.Value(unitKey{}).(*unit)
	if !ok {
		missing(function)
	}
	chain, _ := ctx.Value(computingKey{}).(*computing)
	for c := chain; c != nil; c = c.parent {
		if c.key == key {
			panic(fmt.Sprintf("%s: the function calls itself with the same key while it computes the value, so it would wait for itself forever; compute the inner value with another function or key", function))
		}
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
			u.compute(context.WithValue(ctx, computingKey{}, &computing{key, chain}), key, m, compute)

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

func (u *unit) compute(ctx context.Context, key any, m *memo, compute func(ctx context.Context) (any, error)) {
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

	m.value, m.err = compute(ctx)
	finished = true
}
