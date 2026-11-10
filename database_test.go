package laravel_test

import (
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
