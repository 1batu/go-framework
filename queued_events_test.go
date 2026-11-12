package laravel_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/db/sqlite"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/queue"
	"github.com/laravel/go-framework/queue/queuetest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

// receiptJob is the job of a queued listener of orderPlaced. Names that
// start with "Skip" aren't queued, and those that start with "Fail" fail.
type receiptJob struct {
	Key     string
	OrderID int
	Name    string
}

func (j receiptJob) ShouldQueue() bool { return !strings.HasPrefix(j.Name, "Skip") }

func (receiptJob) JobOptions() queue.Options { return queue.Options{Queue: "emails"} }

func (j receiptJob) Handle(ctx context.Context, app *laravel.App) error {
	note(j.Key, fmt.Sprintf("receipt %d for %s", j.OrderID, j.Name))
	if strings.HasPrefix(j.Name, "Fail") {
		return errors.New("the mail server is down")
	}

	return nil
}

func (j receiptJob) Failed(ctx context.Context, app *laravel.App, err error) error {
	note(j.Key, "failed: "+err.Error())
	return nil
}

func queueReceipt(key string) func(e orderPlaced) receiptJob {
	return func(e orderPlaced) receiptJob { return receiptJob{Key: key, OrderID: e.OrderID, Name: e.Name} }
}

func TestAQueuedListenerRunsItsJobOnTheQueue(t *testing.T) {
	key := t.Name()
	app, err := laravel.New(laravel.Options{
		Config:    laraveltest.Config(),
		Env:       config.NewEnv(nil),
		Listeners: []laravel.Listener{laravel.ListenQueued(queueReceipt(key))},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })

	for _, name := range []string{"Taylor", "Skipped", "Failing"} {
		err := app.Events().Dispatch(t.Context(), orderPlaced{OrderID: 42, Name: name})
		if name == "Failing" && err == nil {
			t.Error("on the sync connection, the failed job's dispatch succeeded, want its error")
		} else if name != "Failing" && err != nil {
			t.Fatal(err)
		}
	}

	want := []string{"receipt 42 for Taylor", "receipt 42 for Failing", "failed: the mail server is down"}
	if diff := cmp.Diff(want, noted(key)); diff != "" {
		t.Errorf("noted (-want +got):\n%s", diff)
	}
}

func TestAQueuedListenerPushesToItsConnectionWithItsDelay(t *testing.T) {
	options := laravel.Options{
		Config: laraveltest.Config(),
		Env:    config.NewEnv(nil),
		Listeners: []laravel.Listener{
			laravel.ListenQueued(queueReceipt(t.Name())).Connection("discard").Delay(10 * time.Minute),
		},
	}
	// Tests send every job to the default connection, so the listener's
	// own connection shows outside the testing environment.
	options.Config.App.Env = config.Local
	fake := queuetest.Fake(t, &options)
	app, err := laravel.New(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })

	if err := app.Events().Dispatch(t.Context(), orderPlaced{OrderID: 7, Name: "Abigail"}); err != nil {
		t.Fatal(err)
	}

	queuetest.AssertPushed(fake, func(job queuetest.Job[receiptJob]) bool {
		return job.Job.OrderID == 7 && job.Connection == "discard" && job.Queue == "emails" && job.Delay == 10*time.Minute
	})
	queuetest.AssertPushedTimes[receiptJob](fake, 1)
}

func TestQueueSettingsOnListenersThatCantUseThemStopTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config: laraveltest.Config(),
		Env:    config.NewEnv(nil),
		Listeners: []laravel.Listener{
			laravel.Listen(func(context.Context, *laravel.App, orderPlaced) error { return nil }).Delay(time.Minute),
			laravel.ListenQueued(queueReceipt(t.Name())).Connection("reports"),
		},
	})

	for _, want := range []string{
		"laravel: Delay applies to a queued listener, but this listener isn't one: make it with laravel.ListenQueued",
		`laravel: the queued listener laravel_test.receiptJob can't push to the queue connection "reports": queue: there is no queue connection named "reports"`,
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("New returned %v, want an error that contains %q", err, want)
		}
	}
}

func TestJobsDispatchedThroughATransactionWaitForItsCommit(t *testing.T) {
	var recorder *queuetest.Recorder
	options := laravel.Options{
		Drivers:   []db.Driver{sqlite.Driver},
		Config:    laraveltest.Config(),
		Jobs:      []any{noteJob{}},
		Listeners: []laravel.Listener{laravel.ListenQueued(queueReceipt(t.Name()))},
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Post("/orders", func(r *web.Request) *web.Response {
				name := r.String("name")
				err := r.DB().Transaction(r.Context(), func(tx *db.DB) error {
					if err := tx.Events().Dispatch(r.Context(), orderPlaced{OrderID: 1, Name: name}); err != nil {
						return err
					}
					q := r.Queue().In(tx)
					if _, err := q.Dispatch(r.Context(), noteJob{Note: name}); err != nil {
						return err
					}
					if _, err := q.Bulk(r.Context(), noteJob{Note: name + " in bulk"}); err != nil {
						return err
					}
					if _, err := q.Chain(noteJob{Note: name + " chained"}).Dispatch(r.Context()); err != nil {
						return err
					}
					if _, err := q.Batch(noteJob{Note: name + " batched"}).Name(name).Dispatch(r.Context()); err != nil {
						return err
					}
					if len(queuetest.Pushed[noteJob](recorder)) > 0 || len(queuetest.Pushed[receiptJob](recorder)) > 0 || len(recorder.Batches()) > 0 {
						return errors.New("a job was pushed before the commit")
					}
					if name == "Rolled back" {
						return errors.New("payment declined")
					}
					return nil
				})
				if err != nil {
					return web.Abort(402)
				}
				return web.NoContent()
			})
		}},
	}
	options.Config.Database.URL = "sqlite::memory:"
	recorder = queuetest.Fake(t, &options)
	client := laraveltest.New(t, options, laraveltest.RefreshDatabase)

	client.PostJSON("/api/orders", map[string]string{"name": "Taylor"}).AssertNoContent()
	client.PostJSON("/api/orders", map[string]string{"name": "Rolled back"}).AssertStatus(402)

	var notes []string
	for _, job := range queuetest.Pushed[noteJob](recorder) {
		notes = append(notes, job.Job.Note)
	}
	for _, job := range queuetest.Pushed[receiptJob](recorder) {
		notes = append(notes, "receipt for "+job.Job.Name)
	}
	for _, batch := range recorder.Batches() {
		notes = append(notes, "batch "+batch.Name)
	}
	want := []string{"Taylor", "Taylor in bulk", "Taylor chained", "receipt for Taylor", "batch Taylor"}
	if diff := cmp.Diff(want, notes); diff != "" {
		t.Errorf("pushed (-want +got):\n%s", diff)
	}
}

func TestTheWorkersQueueEventsReachTheApplicationsListeners(t *testing.T) {
	eachDatabase(t, func(t *testing.T, cfg *config.Config, conn *db.DB) {
		createQueueTables(t, conn)
		cfg.Queue.Default = "database"
		jobs := cfg.Queue.Connections["database"]
		jobs.Table = "apptest_jobs"
		cfg.Queue.Connections["database"] = jobs
		cfg.Queue.Failed.Table = "apptest_failed_jobs"
		cfg.Queue.Batches = config.JobBatches{Table: "apptest_job_batches", JobsTable: "apptest_job_batch_jobs"}
		key := t.Name()
		options := laravel.Options{
			Config:  cfg,
			Drivers: databaseDrivers,
			Listeners: []laravel.Listener{
				laravel.ListenQueued(queueReceipt(key)),
				laravel.Listen(func(_ context.Context, _ *laravel.App, e queue.JobProcessed) error {
					note(key, fmt.Sprintf("processed %s on %s: %s", e.Job.Name, e.Job.Queue, e.Outcome))
					return nil
				}),
				laravel.Listen(func(_ context.Context, _ *laravel.App, e queue.JobFailed) error {
					note(key, fmt.Sprintf("job failed: %v", e.Err))
					return nil
				}),
			},
		}
		client := laraveltest.New(t, options)

		for _, name := range []string{"Taylor", "Failing"} {
			if err := client.App().Events().Dispatch(t.Context(), orderPlaced{OrderID: 3, Name: name}); err != nil {
				t.Fatal(err)
			}
		}
		if got := noted(key); len(got) > 0 {
			t.Fatalf("the jobs ran at dispatch: %q", got)
		}
		client.Command("queue:work --queue=emails --stop-when-empty").AssertSuccessful()

		name := "github.com/laravel/go-framework_test.receiptJob"
		want := []string{
			"receipt 3 for Taylor", "processed " + name + " on emails: " + queue.Succeeded.String(),
			"receipt 3 for Failing", "failed: the mail server is down", "job failed: the mail server is down", "processed " + name + " on emails: " + queue.Failed.String(),
		}
		if diff := cmp.Diff(want, noted(key)); diff != "" {
			t.Errorf("noted (-want +got):\n%s", diff)
		}
	})
}

func TestDispatchSyncInATransactionRunsTheJobAtOnce(t *testing.T) {
	key := t.Name()
	options := laravel.Options{Drivers: []db.Driver{sqlite.Driver}, Config: laraveltest.Config(), Jobs: []any{noteJob{}}}
	options.Config.Database.URL = "sqlite::memory:"
	client := laraveltest.New(t, options, laraveltest.RefreshDatabase)
	app := client.App()

	err := app.DB().Transaction(t.Context(), func(tx *db.DB) error {
		err := app.Queue().In(tx).DispatchSync(t.Context(), noteJob{Key: key, Note: "now", Fail: 1})
		if err == nil || err.Error() != "now failed" {
			t.Errorf("DispatchSync returned %v, want the job's own error", err)
		}
		if diff := cmp.Diff([]string{"now", "failed: now failed"}, noted(key)); diff != "" {
			t.Errorf("before the commit, noted (-want +got):\n%s", diff)
		}
		return nil
	})
	if err != nil {
		t.Errorf("the transaction returned %v, want nil", err)
	}
}
