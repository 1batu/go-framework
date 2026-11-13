package laravel_test

import (
	"context"
	"testing"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"

	laravel "github.com/laravel/go-framework"
)

var sink *config.Config

func BenchmarkConfigFromARequest(b *testing.B) {
	var ctx context.Context
	options := laravel.Options{Config: laraveltest.Config(), Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
		route.Get("/ctx", func(r *web.Request) *web.Response {
			ctx = r.Context()

			return web.NoContent()
		})
	}}}
	laraveltest.New(b, options).Get("/api/ctx").AssertNoContent()

	for b.Loop() {
		sink = config.From(ctx)
	}
}
