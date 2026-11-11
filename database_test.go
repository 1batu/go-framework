package laravel_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/db/mysql"
	"github.com/laravel/go-framework/db/postgres"
	"github.com/laravel/go-framework/db/sqlite"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

func sum(r *web.Request) *web.Response {
	var total int64
	if err := r.DB().SelectOne(r.Context(), &total, "select ? + ?", 2, 3); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]int64{"total": total})
}

func TestHandlersQueryTheDatabaseThatDatabaseURLNames(t *testing.T) {
	options := laravel.Options{
		Routes:  laravel.Routes{API: func(route *routing.Router) { route.Get("/sum", sum) }},
		Drivers: []db.Driver{sqlite.Driver},
		Config:  laraveltest.Config(),
	}
	options.Config.Database.URL = "sqlite::memory:"

	laraveltest.New(t, options).Get("/api/sum").AssertOK().AssertJSON(map[string]int64{"total": 5})
}

func TestQueriesWithoutADatabaseURLSayToSetIt(t *testing.T) {
	options := laravel.Options{Routes: laravel.Routes{API: func(route *routing.Router) { route.Get("/sum", sum) }}}

	laraveltest.New(t, options).Get("/api/sum").AssertStatus(500).AssertJSONPath("message", "laravel: the application has no database: set DATABASE_URL, such as postgres://postgres@127.0.0.1/laravel")
}

func TestARowThatIsntFoundIsAPlain404OutsideDebugMode(t *testing.T) {
	for _, debug := range []bool{false, true} {
		t.Run(fmt.Sprintf("debug=%v", debug), func(t *testing.T) {
			show := func(r *web.Request) *web.Response {
				var post struct{ ID int64 }
				if err := r.DB().Table("posts").Where("id", "=", r.PathValue("post")).First(r.Context(), &post); err != nil {
					return web.Fail(err)
				}

				return web.JSON(post)
			}
			options := laravel.Options{
				Routes: laravel.Routes{
					Web: func(route *routing.Router) { route.Get("/posts/{post}", show) },
					API: func(route *routing.Router) { route.Get("/posts/{post}", show) },
				},
				Drivers: []db.Driver{sqlite.Driver},
				Config:  laraveltest.Config(),
				Migrations: []db.Migration{{Name: "2026_11_10_000000_create_posts_table", Run: func(ctx context.Context, tx *db.DB) error {
					return tx.Schema().Create(ctx, "posts", func(table *db.Blueprint) { table.ID() })
				}}},
			}
			options.Config.App.Debug = debug
			options.Config.Database.URL = "sqlite::memory:"
			client := laraveltest.New(t, options, laraveltest.RefreshDatabase)

			message := "Not Found"
			if debug {
				message = "db: no row in posts matched the query"
			}
			client.Get("/api/posts/7").AssertNotFound().AssertJSON(map[string]string{"message": message})
			page := client.Get("/posts/7").AssertNotFound().AssertSee("Not Found")
			if debug {
				page.AssertSee(message)
			} else {
				page.AssertDontSee("posts")
			}
		})
	}
}

func TestDatabaseStoresWithoutADatabaseURLDontStart(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.Session.Driver = "database"
	cfg.Cache.Store = "database"

	_, err := laravel.New(laravel.Options{Config: cfg})
	if err == nil || !strings.Contains(err.Error(), "SESSION_DRIVER is set to database, but the application has no database: set DATABASE_URL") || !strings.Contains(err.Error(), "CACHE_STORE is set to database, but the application has no database: set DATABASE_URL") {
		t.Fatalf("New returned %v, want an error about both stores", err)
	}
}

func TestAnApplicationWithoutTheURLsDriverDoesntStart(t *testing.T) {
	cfg := laraveltest.Config()
	cfg.Database.URL = "postgres://postgres@127.0.0.1/laravel"
	cfg.Cache.Store = "redis"

	_, err := laravel.New(laravel.Options{Config: cfg, Drivers: []db.Driver{sqlite.Driver}})
	if err == nil || !strings.Contains(err.Error(), "add the driver for postgres") || !strings.Contains(err.Error(), "CACHE_STORE") {
		t.Fatalf("New returned %v, want an error about both the missing driver and CACHE_STORE", err)
	}
}

func TestHandlersQueryNamedConnections(t *testing.T) {
	urls := map[string]string{
		"sqlite":   "sqlite::memory:",
		"postgres": os.Getenv("OMEGA_TEST_POSTGRES_URL"),
		"mysql":    os.Getenv("OMEGA_TEST_MYSQL_URL"),
	}
	for name, url := range urls {
		t.Run(name, func(t *testing.T) {
			if url == "" {
				t.Skip("no database URL is set")
			}

			report := func(r *web.Request) *web.Response {
				reporting := r.Connection("reporting")
				var total int64
				if err := reporting.SelectOne(r.Context(), &total, "select 2 + 3"); err != nil {
					return web.Fail(err)
				}

				return web.JSON(map[string]any{"dialect": reporting.Dialect().String(), "total": total})
			}
			options := laravel.Options{
				Routes:  laravel.Routes{API: func(route *routing.Router) { route.Get("/report", report) }},
				Drivers: []db.Driver{sqlite.Driver, postgres.Driver, mysql.Driver},
				Config:  laraveltest.Config(),
			}
			options.Config.Database.URL = "sqlite::memory:"
			options.Config.Database.Connections = map[string]config.Connection{"reporting": {URL: url}}

			laraveltest.New(t, options).Get("/api/report").AssertOK().AssertJSON(map[string]any{"dialect": name, "total": 5})
		})
	}
}

func TestNamedConnectionsExplainWhatsMissing(t *testing.T) {
	options := laravel.Options{Drivers: []db.Driver{sqlite.Driver}, Config: laraveltest.Config()}
	options.Config.Database.Connections = map[string]config.Connection{"reporting": {}, "audit": {URL: "sqlite::memory:"}}
	app, err := laravel.New(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })

	_, err = app.Connection("reporting").Exec(t.Context(), "select 1")
	if want := "laravel: the database connection reporting has no URL: set it in config.Database.Connections"; err == nil || err.Error() != want {
		t.Errorf("a connection without a URL returned %v, want %q", err, want)
	}

	defer func() {
		want := `web: the application has no database connection named "reportng": its connections are audit, reporting`
		if got := fmt.Sprint(recover()); got != want {
			t.Errorf("an unknown name panicked with %q, want %q", got, want)
		}
	}()
	app.Connection("reportng")
}

func TestANamedConnectionWithoutItsDriverDoesntStart(t *testing.T) {
	options := laravel.Options{Drivers: []db.Driver{sqlite.Driver}, Config: laraveltest.Config()}
	options.Config.Database.Connections = map[string]config.Connection{"reporting": {URL: "postgres://reports@127.0.0.1/reporting"}}

	_, err := laravel.New(options)
	if err == nil || !strings.Contains(err.Error(), "the database connection reporting: db: the database URL's scheme is postgres") {
		t.Errorf("New returned %v, want an error naming the connection and its scheme", err)
	}
}
