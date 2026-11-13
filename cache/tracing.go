package cache

import (
	"context"
	"path"
	"reflect"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/laravel/go-framework/internal/telemetry"
)

// traced runs a cache's operations on its store, each in a span of the
// context's span.
type traced struct{ store Store }

// ops returns the cache's store, with its operations traced.
func (c *Cache) ops() traced {
	return traced{c.store}
}

func (t traced) Get(ctx context.Context, key string) ([]byte, error) {
	ctx, span := t.start(ctx, "cache.get", key)
	value, err := t.store.Get(ctx, key)
	if span != nil {
		span.SetAttributes(attribute.Bool("cache.hit", value != nil))
		telemetry.End(span, err)
	}

	return value, err
}

func (t traced) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	ctx, span := t.start(ctx, "cache.put", key)
	err := t.store.Put(ctx, key, value, ttl)
	t.end(span, err)

	return err
}

func (t traced) CompareAndSwap(ctx context.Context, key string, old, value []byte, ttl time.Duration) (bool, error) {
	ctx, span := t.start(ctx, "cache.put", key)
	swapped, err := t.store.CompareAndSwap(ctx, key, old, value, ttl)
	t.end(span, err)

	return swapped, err
}

func (t traced) Increment(ctx context.Context, key string, by int64) (int64, bool, error) {
	ctx, span := t.start(ctx, "cache.increment", key)
	n, ok, err := t.store.Increment(ctx, key, by)
	t.end(span, err)

	return n, ok, err
}

func (t traced) Forget(ctx context.Context, key string) error {
	ctx, span := t.start(ctx, "cache.remove", key)
	err := t.store.Forget(ctx, key)
	t.end(span, err)

	return err
}

func (t traced) Flush(ctx context.Context) error {
	ctx, span := t.start(ctx, "cache.flush", "")
	err := t.store.Flush(ctx)
	t.end(span, err)

	return err
}

// start starts an operation's span, or returns a nil span when ctx has no
// span to be its parent.
func (t traced) start(ctx context.Context, operation, key string) (context.Context, trace.Span) {
	tracer := telemetry.Child(ctx)
	if tracer == nil {
		return ctx, nil
	}
	attrs := []attribute.KeyValue{attribute.String("cache.store", storeName(t.store))}
	if key != "" {
		attrs = append(attrs, attribute.String("cache.key", key))
	}

	return tracer.Start(ctx, operation, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(attrs...))
}

func (t traced) end(span trace.Span, err error) {
	if span != nil {
		telemetry.End(span, err)
	}
}

// storeName names a store for its spans: memory, database, failover, or
// discard for this package's stores, and the package's name for another's,
// such as redis.
func storeName(store Store) string {
	switch store.(type) {
	case *MemoryStore:
		return "memory"
	case *DatabaseStore:
		return "database"
	case *FailoverStore:
		return "failover"
	case DiscardStore, *DiscardStore:
		return "discard"
	}
	typ := reflect.TypeOf(store)
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}

	return path.Base(typ.PkgPath())
}
