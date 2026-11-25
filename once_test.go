package laravel_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

func TestOnceRunsOncePerRequest(t *testing.T) {
	var calls atomic.Int64
	count := laravel.Once(func(ctx context.Context) (int64, error) {
		return calls.Add(1), nil
	})
	client := laraveltest.New(t, laravel.Options{Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
		route.Get("/count", func(r *web.Request) *web.Response {
			first, _ := count(r)
			second, _ := count(r)
			var background int64
			done := make(chan struct{})
			r.Background(func(ctx context.Context) error {
				defer close(done)
				background, _ = count(ctx)

				return nil
			})
			<-done

			return web.Text(fmt.Sprint(first, second, background))
		})
	}}})

	client.Get("/api/count").AssertOK().AssertSee("1 1 1")
	client.Get("/api/count").AssertOK().AssertSee("2 2 2")
}

func TestOnceCallsAtTheSameTimeShareTheFirst(t *testing.T) {
	var calls atomic.Int64
	release := make(chan struct{})
	slow := laravel.Once(func(ctx context.Context) (int64, error) {
		<-release

		return calls.Add(1), nil
	})
	ctx := laraveltest.New(t, laravel.Options{}).Context()

	var wg sync.WaitGroup
	results := make([]int64, 8)
	for i := range results {
		wg.Go(func() { results[i], _ = slow(ctx) })
	}
	close(release)
	wg.Wait()

	for _, result := range results {
		if result != 1 {
			t.Fatalf("the calls returned %v, want every call to share the first's value", results)
		}
	}
}

func TestOnceForRemembersEachKey(t *testing.T) {
	var calls atomic.Int64
	find := laravel.OnceFor(func(ctx context.Context, id int64) (string, error) {
		calls.Add(1)

		return fmt.Sprintf("user %d", id), nil
	})
	ctx := laraveltest.New(t, laravel.Options{}).Context()

	first, _ := find(ctx, 1)
	again, _ := find(ctx, 1)
	other, _ := find(ctx, 2)
	if first != "user 1" || again != "user 1" || other != "user 2" || calls.Load() != 2 {
		t.Errorf("OnceFor returned %q, %q, %q after %d calls, want one call per key", first, again, other, calls.Load())
	}
}

func TestOnceForgetsACallThatPanicked(t *testing.T) {
	var calls atomic.Int64
	flaky := laravel.Once(func(ctx context.Context) (int64, error) {
		if calls.Add(1) == 1 {
			panic("the first call fails")
		}

		return calls.Load(), nil
	})
	ctx := laraveltest.New(t, laravel.Options{}).Context()

	func() {
		defer func() { _ = recover() }()
		_, _ = flaky(ctx)
	}()
	if value, err := flaky(ctx); err != nil || value != 2 {
		t.Errorf("Once returned %d, %v after a panic, want the next call to run again", value, err)
	}
}
