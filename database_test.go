package laravel_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/db"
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
