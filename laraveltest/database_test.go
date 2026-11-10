package laraveltest_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strings"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/db/mysql"
	"github.com/laravel/go-framework/db/postgres"
	"github.com/laravel/go-framework/db/sqlite"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

var migrations = []db.Migration{
	{Name: "2026_11_10_120000_create_laraveltest_flights_table", Run: func(ctx context.Context, tx *db.DB) error {
		return tx.Schema().Create(ctx, "laraveltest_flights", func(table *db.Blueprint) {
			table.ID()
			table.String("name").Unique()
			table.String("status").Nullable()
		})
	}},
}

// flights is an application that books flights, and books two at once in a
// transaction that fails when the second name is taken.
func flights(databaseURL string) laravel.Options {
	options := laravel.Options{
		Drivers:    []db.Driver{postgres.Driver, mysql.Driver, sqlite.Driver},
		Migrations: migrations,
		Config:     laraveltest.Config(),
		Routes: laravel.Routes{API: func(route *routing.Router) {
			route.Post("/flights", func(r *web.Request) *web.Response {
				err := r.DB().Table("laraveltest_flights").Insert(r.Context(), db.Values{"name": r.Input("name"), "status": nil})
				if err != nil {
					return web.Fail(err)
				}

				return web.NoContent()
			})
			route.Post("/pairs", func(r *web.Request) *web.Response {
				err := r.DB().Transaction(r.Context(), func(tx *db.DB) error {
					for _, name := range []any{r.Input("first"), r.Input("second")} {
						if err := tx.Table("laraveltest_flights").Insert(r.Context(), db.Values{"name": name, "status": "paired"}); err != nil {
							return err
						}
					}

					return nil
				})
				if db.IsUniqueViolation(err) {
					return web.Abort(409)
				}
				if err != nil {
					return web.Fail(err)
				}

				return web.NoContent()
			})
		}},
	}
	options.Config.Database.URL = databaseURL

	return options
}

func eachDatabase(t *testing.T, test func(t *testing.T, databaseURL string)) {
	for _, u := range []struct{ name, url string }{
		{"sqlite", "sqlite::memory:"},
		{"postgres", os.Getenv("OMEGA_TEST_POSTGRES_URL")},
		{"mysql", os.Getenv("OMEGA_TEST_MYSQL_URL")},
	} {
		t.Run(u.name, func(t *testing.T) {
			if u.url == "" {
				t.Skip("no database URL is set")
			}

			test(t, u.url)
		})
	}
}

func TestRefreshDatabaseRollsBackEachClientsWrites(t *testing.T) {
	eachDatabase(t, func(t *testing.T, databaseURL string) {
		first := laraveltest.New(t, flights(databaseURL), laraveltest.RefreshDatabase)
		first.PostJSON("/api/flights", map[string]any{"name": "LAX"}).AssertNoContent()
		first.AssertDatabaseHas("laraveltest_flights", db.Values{"name": "LAX", "status": nil}).
			AssertDatabaseMissing("laraveltest_flights", db.Values{"name": "JFK"}).
			AssertDatabaseCount("laraveltest_flights", 1)

		// Another client has a transaction of its own, which doesn't see
		// the first one's row.
		second := laraveltest.New(t, flights(databaseURL), laraveltest.RefreshDatabase)
		second.AssertDatabaseCount("laraveltest_flights", 0)
		second.PostJSON("/api/flights", map[string]any{"name": "JFK"}).AssertNoContent()
		first.AssertDatabaseMissing("laraveltest_flights", db.Values{"name": "JFK"})
	})
}

func TestAHandlersTransactionIsASavepointInTheTestsTransaction(t *testing.T) {
	eachDatabase(t, func(t *testing.T, databaseURL string) {
		client := laraveltest.New(t, flights(databaseURL), laraveltest.RefreshDatabase)

		client.PostJSON("/api/pairs", map[string]any{"first": "SFO", "second": "ORD"}).AssertNoContent()
		// The second name is taken, so the savepoint rolls back SEA too,
		// and the test's transaction carries on.
		client.PostJSON("/api/pairs", map[string]any{"first": "SEA", "second": "SFO"}).AssertStatus(409)

		client.AssertDatabaseCount("laraveltest_flights", 2).
			AssertDatabaseMissing("laraveltest_flights", db.Values{"name": "SEA"})
	})
}

func TestATestCarriesOnAfterAStatementFails(t *testing.T) {
	eachDatabase(t, func(t *testing.T, databaseURL string) {
		client := laraveltest.New(t, flights(databaseURL), laraveltest.RefreshDatabase)

		client.PostJSON("/api/flights", map[string]any{"name": "LAX"}).AssertNoContent()
		client.PostJSON("/api/flights", map[string]any{"name": "LAX"}).AssertStatus(500)
		client.AssertDatabaseCount("laraveltest_flights", 1)

		_, err := client.DB().Table("laraveltest_flights").InsertGetID(t.Context(), db.Values{"name": "LAX"})
		if !db.IsUniqueViolation(err) {
			t.Fatalf("inserting a taken name returned %v, want a unique violation", err)
		}
		client.PostJSON("/api/flights", map[string]any{"name": "JFK"}).AssertNoContent()
		client.AssertDatabaseCount("laraveltest_flights", 2)
	})
}

func TestRefreshDatabaseTestsOnATestDatabaseItCreates(t *testing.T) {
	serverURL := os.Getenv("OMEGA_TEST_POSTGRES_URL")
	if serverURL == "" {
		t.Skip("no database URL is set")
	}
	u, err := url.Parse(serverURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/laraveltest_app"
	t.Setenv("DATABASE_URL", u.String())

	server, err := db.Open(db.Config{URL: serverURL}, postgres.Driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = server.Exec(context.Background(), `drop database if exists "laraveltest_app_test" with (force)`)
		_ = server.Close()
	})
	if _, err := server.Exec(t.Context(), `drop database if exists "laraveltest_app_test" with (force)`); err != nil {
		t.Fatal(err)
	}

	options := flights("")
	client := laraveltest.New(t, options, laraveltest.RefreshDatabase)
	client.PostJSON("/api/flights", map[string]any{"name": "LAX"}).AssertNoContent()

	var name string
	if err := client.DB().SelectOne(t.Context(), &name, "select current_database()"); err != nil || name != "laraveltest_app_test" {
		t.Errorf("the test ran on %q (%v), want laraveltest_app_test", name, err)
	}
}

func TestRefreshDatabaseRefusesAURLWithoutADatabase(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://postgres@127.0.0.1:1")

	failing := &recorder{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		laraveltest.New(failing, flights(""), laraveltest.RefreshDatabase)
	}()
	<-done

	want := "laraveltest: DATABASE_URL names no database, so RefreshDatabase can't name a test database beside it: add one, such as postgres://postgres@127.0.0.1/laravel"
	if len(failing.failures) != 1 || failing.failures[0] != want {
		t.Errorf("the failures are %q, want %q", failing.failures, want)
	}
}

// recorder records the failures an assertion reports.
type recorder struct {
	testing.TB
	failures []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, strings.TrimSpace(fmt.Sprintf(format, args...)))
}

// Fatalf records the failure and stops the goroutine, as t.Fatalf does.
func (r *recorder) Fatalf(format string, args ...any) {
	r.Errorf(format, args...)
	runtime.Goexit()
}

func TestAFailedDatabaseAssertionShowsTheTablesRows(t *testing.T) {
	failing := &recorder{TB: t}
	client := laraveltest.New(failing, flights("sqlite::memory:"), laraveltest.RefreshDatabase)
	client.PostJSON("/api/flights", map[string]any{"name": "LAX"})

	client.AssertDatabaseHas("laraveltest_flights", db.Values{"name": "JFK"})
	client.AssertDatabaseMissing("laraveltest_flights", db.Values{"name": "LAX"})
	client.AssertDatabaseCount("laraveltest_flights", 3)

	want := []string{
		"no row in laraveltest_flights has name=JFK\nits first rows are:\n  id=1 name=LAX status=NULL",
		"1 rows in laraveltest_flights have name=LAX, want none\nits first rows are:\n  id=1 name=LAX status=NULL",
		"laraveltest_flights has 1 rows, want 3",
	}
	if len(failing.failures) != len(want) {
		t.Fatalf("the failures are %q, want %d", failing.failures, len(want))
	}
	for i := range want {
		if failing.failures[i] != want[i] {
			t.Errorf("failure %d is:\n%s\nwant:\n%s", i, failing.failures[i], want[i])
		}
	}
}
