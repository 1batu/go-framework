package redis_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/redis"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/web"
)

// These tests keep their keys in databases 10 and 11, so they can't touch
// the keys of other packages' tests, which run at the same time.
const defaultDB, cacheDB = 10, 11

// testConfig returns a test application's configuration with its Redis
// connections on the server in OMEGA_TEST_REDIS_URL, and skips the test
// when it isn't set.
func testConfig(t *testing.T) *config.Config {
	t.Helper()
	url := os.Getenv("OMEGA_TEST_REDIS_URL")
	if url == "" {
		t.Skip("OMEGA_TEST_REDIS_URL isn't set")
	}
	cfg := laraveltest.Config()
	cfg.Redis.Connections["default"] = config.RedisConnection{URL: url, DB: defaultDB}
	cfg.Redis.Connections["cache"] = config.RedisConnection{URL: url, DB: cacheDB}
	cfg.Cache.Prefix = "redistest_" + strings.ReplaceAll(t.Name(), "/", "_") + "_"

	forget := func() {
		for _, db := range []int{defaultDB, cacheDB} {
			options, err := goredis.ParseURL(url)
			if err != nil {
				t.Fatal(err)
			}
			options.DB = db
			client := goredis.NewClient(options)
			if keys := client.Keys(context.Background(), cfg.Cache.Prefix+"*").Val(); len(keys) > 0 {
				client.Del(context.Background(), keys...)
			}
			_ = client.Close()
		}
	}
	forget()
	t.Cleanup(forget)

	return cfg
}

func TestHandlersAndCommandsShareAConnectionsClient(t *testing.T) {
	cfg := testConfig(t)
	key := cfg.Cache.Prefix + "views"
	client := laraveltest.New(t, laravel.Options{
		Config: cfg,
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Post("/views", func(r *web.Request) *web.Response {
				views, err := r.Redis("default").Incr(r.Context(), key).Result()
				if err != nil {
					return web.Fail(err)
				}
				return web.JSON(views)
			})
		}},
	})
	client.Post("/api/views", nil).AssertOK().AssertSee("1")

	app := client.App()
	first, second := app.Redis("default"), app.Redis("default")
	if first != second {
		t.Error("two calls for one name returned different clients")
	}
	if views, err := first.Get(t.Context(), key).Int(); views != 1 || err != nil {
		t.Errorf("the command's client read %d views (%v), want the handler's 1", views, err)
	}
	if db := app.Redis("cache").Options().DB; db != cacheDB {
		t.Errorf("the cache connection selects database %d, want %d", db, cacheDB)
	}

	defer func() {
		if recovered := recover(); recovered == nil || !strings.Contains(fmt.Sprint(recovered), `no connection named "reports"`) {
			t.Errorf("Redis(reports) panicked with %v, want an error naming the connection", recovered)
		}
	}()
	app.Redis("reports")
}

func TestAnApplicationThatDoesntUseRedisMakesNoClient(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.Redis.Connections["default"] = config.RedisConnection{URL: "bogus://nowhere"}
	app := laraveltest.New(t, laravel.Options{Config: cfg}).App()

	if err := app.Queue().CheckConnection("redis"); err != nil {
		t.Errorf("the redis queue connection can't take jobs: %v", err)
	}
	defer func() {
		if recovered := recover(); recovered == nil || !strings.Contains(fmt.Sprint(recovered), "the connection default") {
			t.Errorf("Redis(default) panicked with %v, want the URL's error", recovered)
		}
	}()
	app.Redis("default")
}

func TestClosingTheApplicationClosesTheClients(t *testing.T) {
	app, err := laravel.New(laravel.Options{Config: testConfig(t)})
	if err != nil {
		t.Fatal(err)
	}
	client := app.Redis("default")
	if err := client.Ping(t.Context()).Err(); err != nil {
		t.Fatal(err)
	}

	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	if err := client.Ping(t.Context()).Err(); err != goredis.ErrClosed {
		t.Errorf("a client pinged after the application closed, with %v, want ErrClosed", err)
	}
}

func TestTheRedisCacheStoreKeepsValuesAndLocksApart(t *testing.T) {
	cfg := testConfig(t)
	cfg.Cache.Store = "redis"
	app := laraveltest.New(t, laravel.Options{Config: cfg}).App()
	ctx := t.Context()
	c := app.Cache()

	if err := c.Put(ctx, "theme", "dark", time.Minute); err != nil {
		t.Fatal(err)
	}
	lock := c.Lock("reports", time.Minute)
	if ok, err := lock.Acquire(ctx); !ok || err != nil {
		t.Fatalf("acquiring returned %v, %v", ok, err)
	}
	defer lock.Release(ctx)

	values, locks := app.Redis("cache"), app.Redis("default")
	if value, err := values.Get(ctx, cfg.Cache.Prefix+"theme").Result(); value != `"dark"` || err != nil {
		t.Errorf("the cache connection holds %q (%v) under the prefixed key, want \"dark\"", value, err)
	}
	if ttl := values.PTTL(ctx, cfg.Cache.Prefix+"theme").Val(); ttl <= 59*time.Second || ttl > time.Minute {
		t.Errorf("the value lives %s, want a minute", ttl)
	}
	if owner, err := locks.Get(ctx, cfg.Cache.Prefix+"reports").Result(); owner != lock.Owner() || err != nil {
		t.Errorf("the default connection holds the lock for %q (%v), want its owner %q", owner, err, lock.Owner())
	}

	if err := c.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if has, _ := c.Has(ctx, "theme"); has {
		t.Error("the value survived a flush")
	}
	if ok, _ := c.Lock("reports", time.Minute).Acquire(ctx); ok {
		t.Error("a flush released the lock, want it kept on the default connection")
	}
}

func TestTheRedisSessionDriverKeepsSessionsInRedis(t *testing.T) {
	cfg := testConfig(t)
	cfg.Session.Driver = "redis"
	client := laraveltest.New(t, laravel.Options{
		Config: cfg,
		Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
			route.Post("/name", func(r *web.Request) *web.Response {
				r.Session().Put("name", r.String("name"))
				return web.NoContent()
			})
			route.Get("/name", func(r *web.Request) *web.Response {
				name, _ := r.Session().Get("name").(string)
				return web.Text("name: " + name)
			})
		}},
	})

	client.Post("/name", url.Values{"name": {"Taylor"}}).AssertNoContent()
	client.Get("/name").AssertSee("name: Taylor")

	sessions := client.App().Redis("default")
	keys, err := sessions.Keys(t.Context(), cfg.Cache.Prefix+"*").Result()
	if err != nil || len(keys) != 1 {
		t.Fatalf("the default connection holds the sessions %v (%v), want one", keys, err)
	}
	if ttl := sessions.PTTL(t.Context(), keys[0]).Val(); ttl <= cfg.Session.Lifetime-time.Minute || ttl > cfg.Session.Lifetime {
		t.Errorf("the session lives %s, want its lifetime of %s", ttl, cfg.Session.Lifetime)
	}
}

func TestAnExistingSessionThatWasDestroyedStaysDestroyed(t *testing.T) {
	cfg := testConfig(t)
	app := laraveltest.New(t, laravel.Options{Config: cfg}).App()
	store := redis.NewSessionStore(app.Redis("default"), cfg.Cache.Prefix, time.Hour)
	ctx := t.Context()
	id := session.NewID()

	if err := store.Write(ctx, id, []byte("cart"), session.Write{Existing: true}); err != nil {
		t.Fatal(err)
	}
	if payload, err := store.Read(ctx, id); payload != nil || err != nil {
		t.Errorf("writing an existing session that isn't stored stored %q (%v), want nothing", payload, err)
	}

	if err := store.Write(ctx, id, []byte("cart"), session.Write{}); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(ctx, id, []byte("cart: 2"), session.Write{Existing: true}); err != nil {
		t.Fatal(err)
	}
	if payload, err := store.Read(ctx, id); string(payload) != "cart: 2" || err != nil {
		t.Errorf("the rewritten session reads %q (%v), want cart: 2", payload, err)
	}

	if err := store.Destroy(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(ctx, id, []byte("cart: 3"), session.Write{Existing: true}); err != nil {
		t.Fatal(err)
	}
	if payload, err := store.Read(ctx, id); payload != nil || err != nil {
		t.Errorf("a request that overlapped the sign-out stored %q (%v), want nothing", payload, err)
	}
}

func TestSettingsThatNameAnUnknownRedisConnectionStopTheApplication(t *testing.T) {
	for want, change := range map[string]func(cfg *config.Config){
		`no connection named "values"`: func(cfg *config.Config) { cfg.Cache.Store, cfg.Cache.RedisConnection = "redis", "values" },
		`no connection named "locks"`: func(cfg *config.Config) {
			cfg.Cache.Store, cfg.Cache.FailoverStores, cfg.Cache.RedisLockConnection = "failover", []string{"redis", "memory"}, "locks"
		},
		`no connection named "sessions"`: func(cfg *config.Config) { cfg.Session.Driver, cfg.Session.Connection = "redis", "sessions" },
		`the queue connection redis uses the Redis connection "queues", which isn't in config.Redis.Connections`: func(cfg *config.Config) {
			redisQueue := cfg.Queue.Connections["redis"]
			redisQueue.Connection = "queues"
			cfg.Queue.Connections["redis"] = redisQueue
			cfg.Queue.Default = "redis"
		},
		`MAIL_QUEUE_CONNECTION is set to "redis"`: func(cfg *config.Config) {
			delete(cfg.Redis.Connections, "default")
			cfg.Mail.QueueConnection = "redis"
		},
	} {
		cfg := laraveltest.Config()
		change(cfg)
		_, err := laravel.New(laravel.Options{Config: cfg})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("New returned %v, want an error containing %q", err, want)
		}
	}

	cfg := laraveltest.Config()
	cfg.Cache.RedisConnection = "values"
	delete(cfg.Redis.Connections, "default")
	if _, err := laravel.New(laravel.Options{Config: cfg}); err != nil {
		t.Errorf("unknown Redis connections stopped an application that doesn't use Redis: %v", err)
	}
}

var ran struct {
	sync.Mutex
	notes map[string][]string
}

type noteJob struct{ Key, Note string }

func (j noteJob) Handle(ctx context.Context, app *laravel.App) error {
	ran.Lock()
	defer ran.Unlock()
	if ran.notes == nil {
		ran.notes = map[string][]string{}
	}
	ran.notes[j.Key] = append(ran.notes[j.Key], j.Note)

	return nil
}

func noted(key string) []string {
	ran.Lock()
	defer ran.Unlock()

	return slices.Clone(ran.notes[key])
}

func TestTheWorkerRunsTheJobsOnARedisQueue(t *testing.T) {
	cfg := testConfig(t)
	cfg.Queue.Default = "redis"
	redisQueue := cfg.Queue.Connections["redis"]
	redisQueue.Queue = "app:" + time.Now().Format(time.RFC3339Nano)
	cfg.Queue.Connections["redis"] = redisQueue
	client := laraveltest.New(t, laravel.Options{Config: cfg, Jobs: []any{noteJob{}}})
	q := client.App().Queue()

	key := t.Name()
	if _, err := q.Bulk(t.Context(), noteJob{Key: key, Note: "a"}, noteJob{Key: key, Note: "b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Delay(time.Hour).Dispatch(t.Context(), noteJob{Key: key, Note: "later"}); err != nil {
		t.Fatal(err)
	}
	sizes, ok, err := q.Sizes(t.Context(), "redis", redisQueue.Queue)
	if err != nil || !ok || sizes.Pending != 2 || sizes.Delayed != 1 || sizes.OldestPending.IsZero() {
		t.Errorf("Sizes returned %+v, %t, %v, want 2 pending, dispatched just now, and 1 delayed", sizes, ok, err)
	}

	client.Command("queue:work --stop-when-empty").AssertSuccessful().
		AssertErrorOutputContains("Processing jobs from `redis:" + redisQueue.Queue + "`.")
	if got := noted(key); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("the worker ran %q, want a and b in order", got)
	}

	client.Command("queue:clear redis").AssertSuccessful().AssertErrorOutputContains("1 job cleared from `redis:" + redisQueue.Queue + "`.")
}
