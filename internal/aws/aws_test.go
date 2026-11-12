package aws

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// gate is a provider that counts its fetches and holds each until the test
// releases it with credentials or an error.
type gate struct {
	calls   atomic.Int32
	started chan struct{}
	results chan result
}

type result struct {
	credentials Credentials
	err         error
}

func newGate() *gate {
	return &gate{started: make(chan struct{}, 16), results: make(chan result)}
}

func (g *gate) Retrieve(ctx context.Context) (Credentials, error) {
	g.calls.Add(1)
	g.started <- struct{}{}
	select {
	case r := <-g.results:
		return r.credentials, r.err
	case <-ctx.Done():
		return Credentials{}, ctx.Err()
	}
}

// clock is a time that the test moves.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestCacheFetchesOnceForConcurrentCallers(t *testing.T) {
	g := newGate()
	c := newCache(g, time.Now)

	var wg sync.WaitGroup
	got := make([]Credentials, 10)
	for i := range got {
		wg.Go(func() {
			got[i], _ = c.Retrieve(t.Context())
		})
	}
	<-g.started
	g.results <- result{credentials: Credentials{AccessKeyID: "shared"}}
	wg.Wait()

	if calls := g.calls.Load(); calls != 1 {
		t.Errorf("fetched %d times, want 1", calls)
	}
	for i, credentials := range got {
		if credentials.AccessKeyID != "shared" {
			t.Errorf("caller %d got %+v", i, credentials)
		}
	}
	if credentials, _ := c.Retrieve(t.Context()); credentials.AccessKeyID != "shared" || g.calls.Load() != 1 {
		t.Errorf("a later call got %+v after %d fetches, want the cached credentials", credentials, g.calls.Load())
	}
}

// A caller that stops waiting gets its context's error, while the fetch
// goes on for the callers that still wait.
func TestCacheFetchOutlivesACancelledCaller(t *testing.T) {
	g := newGate()
	c := newCache(g, time.Now)

	ctx, cancel := context.WithCancel(t.Context())
	cancelled := make(chan error)
	go func() {
		_, err := c.Retrieve(ctx)
		cancelled <- err
	}()
	<-g.started
	cancel()
	if err := <-cancelled; !errors.Is(err, context.Canceled) {
		t.Fatalf("the cancelled caller got %v", err)
	}

	waiting := make(chan Credentials)
	go func() {
		credentials, _ := c.Retrieve(t.Context())
		waiting <- credentials
	}()
	g.results <- result{credentials: Credentials{AccessKeyID: "fetched"}}

	if credentials := <-waiting; credentials.AccessKeyID != "fetched" {
		t.Errorf("the waiting caller got %+v", credentials)
	}
	if calls := g.calls.Load(); calls != 1 {
		t.Errorf("fetched %d times, want 1", calls)
	}
}

func TestCacheRetriesAfterAFailedFetch(t *testing.T) {
	g := newGate()
	c := newCache(g, time.Now)

	go func() {
		<-g.started
		g.results <- result{err: errors.New("unreachable")}
		<-g.started
		g.results <- result{credentials: Credentials{AccessKeyID: "second"}}
	}()

	if _, err := c.Retrieve(t.Context()); err == nil || err.Error() != "unreachable" {
		t.Fatalf("first Retrieve = %v, want the fetch's error", err)
	}
	if credentials, err := c.Retrieve(t.Context()); err != nil || credentials.AccessKeyID != "second" {
		t.Errorf("second Retrieve = %+v, %v", credentials, err)
	}
}

// Credentials that expire within five minutes keep signing while new ones
// are fetched, and expired ones wait for the fetch.
func TestCacheRefreshesBeforeCredentialsExpire(t *testing.T) {
	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	now := &clock{now: start}
	g := newGate()
	c := newCache(g, now.Now)

	go func() {
		<-g.started
		g.results <- result{credentials: Credentials{AccessKeyID: "first", Expires: start.Add(10 * time.Minute)}}
	}()
	if credentials, _ := c.Retrieve(t.Context()); credentials.AccessKeyID != "first" {
		t.Fatalf("Retrieve = %+v", credentials)
	}

	now.advance(4 * time.Minute)
	if credentials, _ := c.Retrieve(t.Context()); credentials.AccessKeyID != "first" || g.calls.Load() != 1 {
		t.Fatalf("with 6 minutes left, Retrieve = %+v after %d fetches, want the cached credentials", credentials, g.calls.Load())
	}

	now.advance(2 * time.Minute)
	if credentials, _ := c.Retrieve(t.Context()); credentials.AccessKeyID != "first" {
		t.Errorf("with 4 minutes left, Retrieve = %+v, want the old credentials while it refreshes", credentials)
	}
	<-g.started

	now.advance(5 * time.Minute)
	expired := make(chan Credentials)
	go func() {
		credentials, _ := c.Retrieve(t.Context())
		expired <- credentials
	}()
	g.results <- result{credentials: Credentials{AccessKeyID: "second", Expires: start.Add(time.Hour)}}

	if credentials := <-expired; credentials.AccessKeyID != "second" {
		t.Errorf("after they expired, Retrieve = %+v, want the refreshed credentials", credentials)
	}
	if calls := g.calls.Load(); calls != 2 {
		t.Errorf("fetched %d times, want 2", calls)
	}
}
