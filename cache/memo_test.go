package cache_test

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/cache"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

// memoApp returns a test client whose cache keeps its values in own, so a
// test can write behind a memo's back.
func memoApp(t *testing.T, own cache.Store, routes laravel.Routes) (*laraveltest.Client, string) {
	t.Helper()
	cfg := laraveltest.Config()

	return laraveltest.New(t, laravel.Options{Config: cfg, Cache: own, Routes: routes}), cfg.Cache.Prefix
}

func TestAMemoRemembersReadsForTheRestOfItsUnitOfWork(t *testing.T) {
	own := cache.NewMemoryStore()
	client, prefix := memoApp(t, own, laravel.Routes{})
	ctx := client.Context()
	if err := cache.Put(ctx, "theme", "dark", time.Hour); err != nil {
		t.Fatal(err)
	}

	memo := cache.Memo(ctx)
	if got, ok, err := memo.Get[string](ctx, "theme"); got != "dark" || !ok || err != nil {
		t.Fatalf("the first read returned %q, %t, %v, want dark", got, ok, err)
	}
	if got, ok, _ := memo.Get[string](ctx, "missing"); ok {
		t.Fatalf("a missing key read %q", got)
	}

	// Writing behind the memo's back changes nothing it remembered, a hit
	// or a miss.
	if err := own.Put(ctx, prefix+"theme", []byte(`"light"`), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := own.Put(ctx, prefix+"missing", []byte(`"found"`), time.Hour); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := memo.Get[string](ctx, "theme"); got != "dark" {
		t.Errorf("the memo read %q again, want the remembered dark", got)
	}
	if has, _ := cache.Memo(ctx).Has(ctx, "missing"); has {
		t.Error("a second memo in the same unit of work didn't remember the miss")
	}
	if values, _ := memo.Many[string](ctx, "theme", "missing"); len(values) != 1 || values["theme"] != "dark" {
		t.Errorf("Many through the memo returned %v, want only the remembered theme", values)
	}

	// A write through the cache itself reaches the memo's next read.
	if err := cache.Put(ctx, "theme", "blue", time.Hour); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := memo.Get[string](ctx, "theme"); got != "blue" {
		t.Errorf("the memo read %q after a write, want the written blue", got)
	}
	if err := cache.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got, ok, _ := memo.Get[string](ctx, "theme"); ok {
		t.Errorf("the memo read %q after a flush, want nothing", got)
	}

	// Another unit of work starts with an empty memo.
	if err := own.Put(ctx, prefix+"theme", []byte(`"green"`), time.Hour); err != nil {
		t.Fatal(err)
	}
	fresh := client.Context()
	if got, _, _ := cache.Memo(fresh).Get[string](fresh, "theme"); got != "green" {
		t.Errorf("a new context's memo read %q, want the store's green", got)
	}
}

func TestEachRequestHasAMemoOfItsOwn(t *testing.T) {
	own := cache.NewMemoryStore()
	prefix := laraveltest.Config().Cache.Prefix
	client, _ := memoApp(t, own, laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
		route.Get("/theme", func(r *web.Request) *web.Response {
			memo := cache.Memo(r)
			before, _, _ := memo.Get[string](r, "theme")
			_ = own.Put(r, prefix+"theme", []byte(`"`+before+`!"`), time.Hour)
			after, _, _ := memo.Get[string](r, "theme")

			return web.Text(before + " " + after)
		})
	}})
	if err := cache.Put(client.Context(), "theme", "dark", time.Hour); err != nil {
		t.Fatal(err)
	}

	client.Get("/api/theme").AssertOK().AssertSee("dark dark")
	client.Get("/api/theme").AssertOK().AssertSee("dark! dark!")
}

func TestAMemoNeedsTheApplicationsContext(t *testing.T) {
	defer func() {
		if message, _ := recover().(string); !strings.HasPrefix(message, "cache.Memo needs the application's context") {
			t.Errorf("reading through a memo with t.Context() panicked with %q, want a panic that names cache.Memo", message)
		}
	}()
	_, _, _ = cache.New(cache.NewMemoryStore(), "").Memo().Get[string](t.Context(), "theme")
}

func TestALockReportsWhetherItIsHeldAndByWhom(t *testing.T) {
	each(t, func(t *testing.T, c *cache.Cache, expire func()) {
		ctx := t.Context()
		owner, other := c.Lock("reports", time.Minute), c.Lock("reports", time.Minute)
		if locked, err := owner.IsLocked(ctx); locked || err != nil {
			t.Errorf("a free lock's IsLocked returned %t, %v, want false", locked, err)
		}
		if ok, err := owner.Acquire(ctx); !ok || err != nil {
			t.Fatalf("acquiring returned %t, %v", ok, err)
		}

		if locked, err := other.IsLocked(ctx); !locked || err != nil {
			t.Errorf("a held lock's IsLocked returned %t, %v, want true", locked, err)
		}
		if owned, err := owner.IsOwned(ctx); !owned || err != nil {
			t.Errorf("the owner's IsOwned returned %t, %v, want true", owned, err)
		}
		if owned, err := other.IsOwned(ctx); owned || err != nil {
			t.Errorf("another owner's IsOwned returned %t, %v, want false", owned, err)
		}
		if owned, _ := c.RestoreLock("reports", owner.Owner()).IsOwned(ctx); !owned {
			t.Error("the restored owner doesn't own the lock")
		}

		expire()
		if locked, err := owner.IsLocked(ctx); locked || err != nil {
			t.Errorf("an expired lock's IsLocked returned %t, %v, want false", locked, err)
		}
	})
}

func TestARestoredLockRefreshesForTheLifetimeItIsGiven(t *testing.T) {
	each(t, func(t *testing.T, c *cache.Cache, expire func()) {
		ctx := t.Context()
		lock := c.Lock("processing", time.Minute)
		if ok, err := lock.Acquire(ctx); !ok || err != nil {
			t.Fatalf("acquiring returned %t, %v", ok, err)
		}

		if ok, err := c.RestoreLock("processing", lock.Owner()).RefreshFor(ctx, time.Hour); !ok || err != nil {
			t.Errorf("the restored owner's RefreshFor returned %t, %v, want true", ok, err)
		}
		if ok, err := c.RestoreLock("processing", "someone else").RefreshFor(ctx, time.Hour); ok || err != nil {
			t.Errorf("another owner's RefreshFor returned %t, %v, want false", ok, err)
		}
	})
}

func TestRefreshForExtendsALockPastItsOwnLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		c := cache.New(cache.NewMemoryStore(), "app_")
		lock := c.Lock("processing", time.Minute)
		if ok, _ := lock.Acquire(ctx); !ok {
			t.Fatal("the lock wasn't acquired")
		}
		if ok, err := c.RestoreLock("processing", lock.Owner()).RefreshFor(ctx, time.Hour); !ok || err != nil {
			t.Fatalf("RefreshFor returned %t, %v", ok, err)
		}

		time.Sleep(30 * time.Minute)
		if ok, _ := c.Lock("processing", time.Minute).Acquire(ctx); ok {
			t.Error("another owner took the lock 30 minutes in, though it was refreshed for an hour")
		}
	})
}

func TestPruneDeletesExpiredRowsAtOnce(t *testing.T) {
	conn := open(t, "sqlite::memory:")
	ctx := t.Context()
	c := cache.New(cache.NewDatabaseStore(conn, "cachetest_cache", "cachetest_locks"), "app_")
	if err := c.Put(ctx, "stale", "old", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := c.Put(ctx, "fresh", "new", time.Hour); err != nil {
		t.Fatal(err)
	}
	if ok, _ := c.Lock("stale", time.Minute).Acquire(ctx); !ok {
		t.Fatal("the lock wasn't acquired")
	}
	for _, statement := range []string{
		"update cachetest_cache set expiration = 1 where " + conn.Dialect().Quote("key") + " = 'app_stale'",
		"update cachetest_locks set expiration = 1",
	} {
		if _, err := conn.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}

	if err := c.Prune(ctx); err != nil {
		t.Fatal(err)
	}

	var keys []string
	if err := db.Table("cachetest_cache").On(conn).Pluck(ctx, "key", &keys); err != nil || len(keys) != 1 || keys[0] != "app_fresh" {
		t.Errorf("the cache table holds %v (%v), want only app_fresh", keys, err)
	}
	var locks []string
	if err := db.Table("cachetest_locks").On(conn).Pluck(ctx, "key", &locks); err != nil || len(locks) != 0 {
		t.Errorf("the locks table holds %v (%v), want no rows", locks, err)
	}
	if err := cache.New(cache.NewMemoryStore(), "").Prune(ctx); err != nil {
		t.Errorf("pruning a store that isn't a PruningStore returned %v, want nil", err)
	}
}
