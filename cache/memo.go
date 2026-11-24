package cache

import (
	"context"
	"sync"

	"github.com/laravel/go-framework/internal/scope"
)

// Memos holds the values that memoized caches, from [Cache.Memo], read in
// one unit of work, such as a request. The framework gives each request,
// job attempt, command, and test context its own Memos. The zero Memos is
// empty and ready to use, and its methods are safe for concurrent use.
type Memos struct {
	mu sync.Mutex
	// values holds each cache's remembered values by key, with nil for a
	// key the store had no value for.
	values map[*Cache]map[string][]byte
}

// memoized is what a memoized cache reads from the application that a
// context carries.
type memoized interface {
	CacheMemos() *Memos
}

// memosOf returns the memos of the unit of work that ctx carries.
func memosOf(ctx context.Context) *Memos {
	return scope.Get[memoized](ctx, "cache.Memo").CacheMemos()
}

func (m *Memos) get(c *Cache, key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	raw, ok := m.values[c][key]

	return raw, ok
}

func (m *Memos) put(c *Cache, key string, raw []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.values == nil {
		m.values = map[*Cache]map[string][]byte{}
	}
	if m.values[c] == nil {
		m.values[c] = map[string][]byte{}
	}
	m.values[c][key] = raw
}

// forget forgets c's remembered values of keys, or all of them without
// keys.
func (m *Memos) forget(c *Cache, keys ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(keys) == 0 {
		delete(m.values, c)
		return
	}
	for _, key := range keys {
		delete(m.values[c], key)
	}
}

// read returns the key's stored value, from the memo when c has one.
func (c *Cache) read(ctx context.Context, key string) ([]byte, error) {
	if !c.memo {
		return c.ops().Get(ctx, c.prefix+key)
	}

	memos := memosOf(ctx)
	if raw, ok := memos.get(c.root, key); ok {
		return raw, nil
	}
	raw, err := c.ops().Get(ctx, c.prefix+key)
	if err != nil {
		return nil, err
	}
	memos.put(c.root, key, raw)

	return raw, nil
}

// forgetMemo forgets what the unit of work that ctx carries remembers of
// keys, or of every key without keys, so a write through any cache of the
// same root reaches the memo's next read. A context without an application
// has no memo to forget.
func (c *Cache) forgetMemo(ctx context.Context, keys ...string) {
	if app, ok := scope.Find[memoized](ctx); ok {
		if memos := app.CacheMemos(); memos != nil {
			memos.forget(c.root, keys...)
		}
	}
}
