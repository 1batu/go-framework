package laravel_test

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/queue"
	"github.com/laravel/go-framework/queuetest"
)

type jobUser struct {
	ID    int64     `json:"id"`
	Name  string    `json:"name"`
	Posts []jobPost `json:"posts,omitzero" model:"has_many,foreign_key=user_id"`
}

func (jobUser) TableName() string { return "apptest_job_users" }

type jobPost struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Title  string `json:"title"`
}

func (jobPost) TableName() string { return "apptest_job_posts" }

// greetJob notes the names and titles its models hold when it runs.
type greetJob struct {
	Key    string
	User   jobUser   `queue:"model"`
	Editor *jobUser  `queue:"model"`
	Posts  []jobPost `queue:"model"`
}

func (greetJob) JobOptions() queue.Options { return queue.Options{Tries: 3} }

func (j greetJob) Handle(ctx context.Context, app *laravel.App) error {
	editor := "none"
	if j.Editor != nil {
		editor = j.Editor.Name
	}
	var titles []string
	for _, p := range j.Posts {
		titles = append(titles, p.Title)
	}
	note(j.Key, fmt.Sprintf("%s, %d posts loaded, editor %s, %v", j.User.Name, len(j.User.Posts), editor, titles))

	return nil
}

func (j greetJob) Failed(ctx context.Context, app *laravel.App, err error) error {
	note(j.Key, "failed")
	return nil
}

type forgetJob struct {
	Key  string
	User jobUser `queue:"model"`
}

func (forgetJob) JobOptions() queue.Options { return queue.Options{DeleteWhenMissingModels: true} }

func (j forgetJob) Handle(ctx context.Context, app *laravel.App) error {
	note(j.Key, "forgot "+j.User.Name)
	return nil
}

type jobRegion struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (jobRegion) TableName() string { return "apptest_job_regions" }

type summarizeJob struct {
	Key    string
	Region jobRegion `queue:"model,connection=reporting"`
}

func (j summarizeJob) Handle(ctx context.Context, app *laravel.App) error {
	note(j.Key, "summarized "+j.Region.Name)
	return nil
}

var modelJobs = []any{greetJob{}, forgetJob{}, noteJob{}, batchNotes{}}

func createJobModelTables(t *testing.T, conn *db.DB) {
	t.Helper()
	schema := conn.Schema()
	for _, table := range []string{"apptest_job_posts", "apptest_job_users"} {
		if err := schema.DropIfExists(t.Context(), table); err != nil {
			t.Fatal(err)
		}
	}
	if err := schema.Create(t.Context(), "apptest_job_users", func(table *db.Blueprint) {
		table.ID()
		table.String("name")
	}); err != nil {
		t.Fatal(err)
	}
	if err := schema.Create(t.Context(), "apptest_job_posts", func(table *db.Blueprint) {
		table.ID()
		table.BigInteger("user_id")
		table.String("title")
	}); err != nil {
		t.Fatal(err)
	}
}

// modelsClient is an application whose default queue connection keeps its
// jobs in conn's database, with the job models' tables there.
func modelsClient(t *testing.T, cfg *config.Config, conn *db.DB, jobs ...any) *laraveltest.Client {
	t.Helper()
	useQueueTables(t, cfg, conn)
	createJobModelTables(t, conn)

	return laraveltest.New(t, laravel.Options{Config: cfg, Jobs: append(jobs, modelJobs...), Drivers: databaseDrivers})
}

func create[T any](t *testing.T, conn *db.DB, m T) T {
	t.Helper()
	if err := model.Create(conn.Context(t.Context()), &m); err != nil {
		t.Fatal(err)
	}

	return m
}

func TestModelFieldsAreStoredAsKeysAndReadAgainBeforeTheJobRuns(t *testing.T) {
	eachDatabase(t, func(t *testing.T, cfg *config.Config, conn *db.DB) {
		client, key := modelsClient(t, cfg, conn), t.Name()
		ctx := client.Context()
		ada, grace := create(t, conn, jobUser{Name: "Ada"}), create(t, conn, jobUser{Name: "Grace"})
		first := create(t, conn, jobPost{UserID: ada.ID, Title: "First"})
		second := create(t, conn, jobPost{UserID: ada.ID, Title: "Second"})
		third := create(t, conn, jobPost{UserID: ada.ID, Title: "Third"})
		ada.Posts = []jobPost{first}

		_, err := client.App().Queue().Bulk(ctx,
			greetJob{Key: key, User: ada, Editor: &grace, Posts: []jobPost{third, first, second}},
			greetJob{Key: key, User: grace},
		)
		if err != nil {
			t.Fatal(err)
		}
		var payloads []string
		if err := db.Table("apptest_jobs").On(conn).OrderBy("id").Pluck(ctx, "payload", &payloads); err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf(`"data":{"Key":%q,"User":%d,"Editor":%d,"Posts":[%d,%d,%d]}`, key, ada.ID, grace.ID, third.ID, first.ID, second.ID)
		if !strings.Contains(payloads[0], want) {
			t.Errorf("the queue stored %s, want the models' IDs, as in %s", payloads[0], want)
		}
		if want := fmt.Sprintf(`"User":%d,"Editor":null,"Posts":[]`, grace.ID); !strings.Contains(payloads[1], want) {
			t.Errorf("the queue stored %s, want %s", payloads[1], want)
		}

		if _, err := db.Table("apptest_job_users").On(conn).Where("id", "=", ada.ID).Update(ctx, db.Values{"name": "Ada Lovelace"}); err != nil {
			t.Fatal(err)
		}
		if err := model.Delete(ctx, &second); err != nil {
			t.Fatal(err)
		}
		client.Command("queue:work --stop-when-empty").AssertSuccessful()

		if got := noted(key); !slices.Equal(got, []string{
			"Ada Lovelace, 0 posts loaded, editor Grace, [Third First]",
			"Grace, 0 posts loaded, editor none, []",
		}) {
			t.Errorf("the jobs noted %q, want the rows as they were when the jobs ran, in the stored order, without the deleted post", got)
		}
		client.AssertDatabaseCount("apptest_jobs", 0)
	})
}

func TestAJobWhoseModelIsGoneFailsForGoodWithoutItsFailedMethod(t *testing.T) {
	eachDatabase(t, func(t *testing.T, cfg *config.Config, conn *db.DB) {
		client, key := modelsClient(t, cfg, conn), t.Name()
		ctx := client.Context()
		ada, grace := create(t, conn, jobUser{Name: "Ada"}), create(t, conn, jobUser{Name: "Grace"})
		id, err := client.App().Queue().Dispatch(ctx, greetJob{Key: key, User: ada, Editor: &grace})
		if err != nil {
			t.Fatal(err)
		}
		if err := model.Delete(ctx, &grace); err != nil {
			t.Fatal(err)
		}

		result := client.Command("queue:work --stop-when-empty").AssertSuccessful()
		if strings.Contains(result.Stderr, "retrying") {
			t.Errorf("the worker retried the job, though its row is gone:\n%s", result.Stderr)
		}
		if got := noted(key); len(got) != 0 {
			t.Errorf("the job noted %q, want neither Handle nor Failed to run", got)
		}
		client.AssertDatabaseCount("apptest_jobs", 0)
		client.AssertDatabaseHas("apptest_failed_jobs", db.Values{
			"job_id": string(id),
			"error":  fmt.Sprintf("queue: the job github.com/laravel/go-framework_test.greetJob can't run, because no laravel_test.jobUser has the ID %d any more", grace.ID),
		})
	})
}

func TestDeleteWhenMissingModelsDeletesTheJobAndEndsItsChain(t *testing.T) {
	eachDatabase(t, func(t *testing.T, cfg *config.Config, conn *db.DB) {
		client, key := modelsClient(t, cfg, conn), t.Name()
		ctx := client.Context()
		ada := create(t, conn, jobUser{Name: "Ada"})
		if _, err := client.App().Queue().Chain(forgetJob{Key: key, User: ada}, noteJob{Key: key, Note: "next"}).Dispatch(ctx); err != nil {
			t.Fatal(err)
		}
		if err := model.Delete(ctx, &ada); err != nil {
			t.Fatal(err)
		}

		client.Command("queue:work --stop-when-empty").AssertSuccessful()
		if got := noted(key); len(got) != 0 {
			t.Errorf("noted %q, want the job deleted without running, and its chain ended", got)
		}
		client.AssertDatabaseCount("apptest_jobs", 0).AssertDatabaseCount("apptest_failed_jobs", 0)

		key = t.Name() + "/batch"
		grace := create(t, conn, jobUser{Name: "Grace"})
		_, err := client.App().Queue().Batch(forgetJob{Key: key, User: grace}, noteJob{Key: key, Note: "b"}).
			Then(batchNotes{Key: key}).Catch(batchNotes{Key: key}).Finally(batchNotes{Key: key}).Dispatch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := model.Delete(ctx, &grace); err != nil {
			t.Fatal(err)
		}
		client.Command("queue:work --stop-when-empty").AssertSuccessful()
		if got := noted(key); len(got) != 3 || got[0] != "b" || !strings.HasPrefix(got[1], "then ") || got[2] != "finally cancelled=false" {
			t.Errorf("noted %q, want the batch to skip the deleted job and finish", got)
		}
	})
}

func TestAModelFieldReadsFromTheConnectionItsTagNames(t *testing.T) {
	eachDatabase(t, func(t *testing.T, cfg *config.Config, conn *db.DB) {
		reportingURL := "sqlite://" + filepath.Join(t.TempDir(), "reporting.sqlite")
		reporting, err := db.Open(db.Config{URL: reportingURL}, databaseDrivers...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = reporting.Close() })
		if err := reporting.Schema().Create(t.Context(), "apptest_job_regions", func(table *db.Blueprint) {
			table.ID()
			table.String("name")
		}); err != nil {
			t.Fatal(err)
		}
		north := create(t, reporting, jobRegion{Name: "North"})
		cfg.Database.Connections = map[string]config.Connection{"reporting": {URL: reportingURL}}
		client, key := modelsClient(t, cfg, conn, summarizeJob{}), t.Name()

		if _, err := client.App().Queue().Dispatch(t.Context(), summarizeJob{Key: key, Region: north}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Table("apptest_job_regions").On(reporting).Where("id", "=", north.ID).Update(t.Context(), db.Values{"name": "North East"}); err != nil {
			t.Fatal(err)
		}
		client.Command("queue:work --stop-when-empty").AssertSuccessful()

		if got := noted(key); !slices.Equal(got, []string{"summarized North East"}) {
			t.Errorf("noted %q, want the region read again from the reporting connection", got)
		}
	})
}

func TestDispatchSyncInATransactionReadsItsModelsThroughIt(t *testing.T) {
	eachDatabase(t, func(t *testing.T, cfg *config.Config, conn *db.DB) {
		createJobModelTables(t, conn)
		client, key := laraveltest.New(t, laravel.Options{Config: cfg, Jobs: modelJobs, Drivers: databaseDrivers}), t.Name()

		err := db.Transaction(client.Context(), func(ctx context.Context) error {
			ada := jobUser{Name: "Ada"}
			if err := model.Create(ctx, &ada); err != nil {
				return err
			}

			return client.App().Queue().DispatchSync(ctx, greetJob{Key: key, User: ada})
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := noted(key); !slices.Equal(got, []string{"Ada, 0 posts loaded, editor none, []"}) {
			t.Errorf("noted %q, want the job to find the row the transaction created", got)
		}
	})
}

func TestTheFakeReadsModelsBackWithoutTheirRelationships(t *testing.T) {
	options := laravel.Options{Config: laraveltest.Config(), Jobs: modelJobs}
	fake := queuetest.New(t)
	fake.Install(t, &options)
	q := laraveltest.New(t, options).App().Queue()

	ada := jobUser{ID: 7, Name: "Ada", Posts: []jobPost{{ID: 1, Title: "First"}}}
	if _, err := q.Dispatch(t.Context(), greetJob{User: ada, Editor: &ada, Posts: ada.Posts}); err != nil {
		t.Fatal(err)
	}

	pushed := fake.Pushed[greetJob]()
	if len(pushed) != 1 {
		t.Fatalf("the fake recorded %d jobs, want 1", len(pushed))
	}
	job := pushed[0].Job
	if job.User.Name != "Ada" || job.User.Posts != nil || job.Editor == nil || job.Editor.Posts != nil || len(job.Posts) != 1 || job.Posts[0].Title != "First" {
		t.Errorf("the fake read back %+v, want the models without their posts", job)
	}
	if len(ada.Posts) != 1 {
		t.Errorf("reading the job back changed the dispatched user's posts to %v", ada.Posts)
	}
}

type badModelTag struct {
	User jobUser `queue:"models"`
}

func (badModelTag) Handle(ctx context.Context, app *laravel.App) error { return nil }

type notAModel struct {
	Name string `queue:"model"`
}

func (notAModel) Handle(ctx context.Context, app *laravel.App) error { return nil }

type unknownConnection struct {
	User jobUser `queue:"model,connection=archive"`
}

func (unknownConnection) Handle(ctx context.Context, app *laravel.App) error { return nil }

func TestJobModelMistakesStopTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{Config: laraveltest.Config(), Jobs: []any{badModelTag{}, notAModel{}, unknownConnection{}}})
	for _, want := range []string{
		`the field laravel_test.badModelTag.User has the tag queue:"models"`,
		`the field laravel_test.notAModel.Name is tagged queue:"model", so it holds a model, a pointer to one, or a slice of them: model: a model is a struct with an ID field, but string is a string`,
		`reads its User field from the database connection "archive", which isn't in config.Database.Connections`,
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("New returned %v, want an error containing %q", err, want)
		}
	}
}

func TestAJobCantHoldAModelWithoutAnID(t *testing.T) {
	q := laraveltest.New(t, laravel.Options{Config: laraveltest.Config(), Jobs: modelJobs}).App().Queue()

	_, err := q.Dispatch(t.Context(), greetJob{User: jobUser{Name: "Ada"}})
	if want := "greetJob's User field holds a laravel_test.jobUser with no ID: create it before you dispatch the job"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Dispatch returned %v, want an error containing %q", err, want)
	}
}
