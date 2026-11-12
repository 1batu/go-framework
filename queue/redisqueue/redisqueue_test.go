package redisqueue_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/queue/queuetest"
	"github.com/laravel/go-framework/queue/redisqueue"
)

// server returns the URL of the Redis server in OMEGA_TEST_REDIS_URL, and
// skips the test when it isn't set.
func server(t *testing.T) string {
	t.Helper()
	url := os.Getenv("OMEGA_TEST_REDIS_URL")
	if url == "" {
		t.Skip("OMEGA_TEST_REDIS_URL isn't set")
	}

	return url
}

func driver(t *testing.T, blockFor time.Duration) *redisqueue.Driver {
	t.Helper()
	options, err := redis.ParseURL(server(t))
	if err != nil {
		t.Fatal(err)
	}
	options.ContextTimeoutEnabled = true
	d := redisqueue.New(redis.NewClient(options), blockFor)
	t.Cleanup(func() { _ = d.Close() })

	return d
}

func TestTheDriverKeepsTheDriverContract(t *testing.T) {
	queuetest.TestDriver(t, driver(t, 0))
}

func TestABlockedWorkerTakesAJobAsSoonAsItsPushed(t *testing.T) {
	d := driver(t, 5*time.Second)
	name := "blocking:" + time.Now().Format(time.RFC3339Nano)

	pushed := make(chan time.Time, 1)
	go func() {
		time.Sleep(200 * time.Millisecond)
		pushed <- time.Now()
		if err := d.Push(context.Background(), name, []byte("job"), 0); err != nil {
			t.Error(err)
		}
	}()

	job, err := d.Reserve(t.Context(), []string{name})
	took := time.Now()
	if err != nil || job == nil || string(job.Payload()) != "job" {
		t.Fatalf("Reserve returned %v, %v, want the pushed job", job, err)
	}
	if wait := took.Sub(<-pushed); wait > time.Second {
		t.Errorf("Reserve took the job %s after it was pushed, want it at once", wait)
	}

	// The token the wait popped went back, and the reservation took it, so
	// a second worker doesn't wake up to an empty queue.
	start := time.Now()
	if job, err := driver(t, time.Second).Reserve(t.Context(), []string{name}); job != nil || err != nil {
		t.Errorf("a second Reserve returned %v, %v, want nil", job, err)
	}
	if waited := time.Since(start); waited < 900*time.Millisecond {
		t.Errorf("a second Reserve returned after %s, want it to wait out its block", waited)
	}
}

func TestABlockedWorkerStopsWaitingWhenItsContextEnds(t *testing.T) {
	d := driver(t, time.Minute)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	job, err := d.Reserve(ctx, []string{"cancelled:" + time.Now().Format(time.RFC3339Nano)})
	if job != nil || err == nil {
		t.Errorf("Reserve returned %v, %v, want the context's error", job, err)
	}
	if waited := time.Since(start); waited > 2*time.Second {
		t.Errorf("Reserve returned after %s, want it to stop with its context", waited)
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
	cfg := laraveltest.Config()
	cfg.Redis.Connections["default"] = config.RedisConnection{URL: server(t)}
	cfg.Queue.Default = "redis"
	redisQueue := cfg.Queue.Connections["redis"]
	redisQueue.Queue = "app:" + time.Now().Format(time.RFC3339Nano)
	cfg.Queue.Connections["redis"] = redisQueue
	client := laraveltest.New(t, laravel.Options{Config: cfg, Jobs: []any{noteJob{}}, Packages: []laravel.Package{redisqueue.Package{}}})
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

func TestARedisQueueWithoutThePackageStopsTheApplication(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.Queue.Default = "redis"

	_, err := laravel.New(laravel.Options{Config: cfg})
	if err == nil || !strings.Contains(err.Error(), "needs redisqueue.Package{} in Options.Packages") {
		t.Errorf("New returned %v, want an error that names the package", err)
	}
}

func TestARedisConnectionWithoutThePackageCantTakeJobs(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Config: laraveltest.Config()})
	q := client.App().Queue()

	if err := q.CheckConnection("sync"); err != nil {
		t.Errorf("CheckConnection(sync) returned %v, want nil", err)
	}
	for name, want := range map[string]string{
		"redis":   "needs redisqueue.Package{} in Options.Packages",
		"nowhere": `there is no queue connection named "nowhere"`,
	} {
		if err := q.CheckConnection(name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("CheckConnection(%s) returned %v, want an error containing %q", name, err, want)
		}
	}
	if result := client.Command("queue:work redis --stop-when-empty").AssertFailed(); result.Err == nil || !strings.Contains(result.Err.Error(), "needs redisqueue.Package{}") {
		t.Errorf("queue:work redis returned %v, want an error that names the package", result.Err)
	}

	withPackage := laraveltest.New(t, laravel.Options{Config: laraveltest.Config(), Packages: []laravel.Package{redisqueue.Package{}}})
	if err := withPackage.App().Queue().CheckConnection("redis"); err != nil {
		t.Errorf("CheckConnection(redis) with the package returned %v, want nil", err)
	}
}

func TestQueueSettingsThatNameRedisWithoutThePackageStopTheApplication(t *testing.T) {
	for name, change := range map[string]func(cfg *config.Config){
		"BROADCAST_QUEUE_CONNECTION": func(cfg *config.Config) { cfg.Broadcasting.QueueConnection = "redis" },
		"MAIL_QUEUE_CONNECTION":      func(cfg *config.Config) { cfg.Mail.QueueConnection = "redis" },
	} {
		cfg := laraveltest.Config()
		change(cfg)
		_, err := laravel.New(laravel.Options{Config: cfg})
		if want := name + ` is set to "redis"`; err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "needs redisqueue.Package{}") {
			t.Errorf("with %s=redis and no package, New returned %v, want an error that names the setting and the package", name, err)
		}

		cfg = laraveltest.Config()
		change(cfg)
		if _, err := laravel.New(laravel.Options{Config: cfg, Packages: []laravel.Package{redisqueue.Package{}}}); err != nil {
			t.Errorf("with %s=redis and the package, New returned %v", name, err)
		}
	}
}

func TestARedisQueueOnAnUnknownConnectionStopsTheApplication(t *testing.T) {
	cfg := laraveltest.Config()
	redisQueue := cfg.Queue.Connections["redis"]
	redisQueue.Connection = "queues"
	cfg.Queue.Connections["redis"] = redisQueue

	_, err := laravel.New(laravel.Options{Config: cfg, Packages: []laravel.Package{redisqueue.Package{}}})
	if err == nil || !strings.Contains(err.Error(), `the queue connection redis uses the Redis connection "queues", which isn't in config.Redis.Connections`) {
		t.Errorf("New returned %v, want an error that names the connection", err)
	}
}
