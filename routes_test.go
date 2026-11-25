package laravel_test

import (
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
)

func TestBareRoutesRunNeitherMiddlewareGroup(t *testing.T) {
	r := routes()
	r.Bare = func(route *routing.Router, _ *config.Config) {
		route.Post("/webhooks/stripe", recall)
	}
	client := laraveltest.New(t, laravel.Options{Routes: r}).WithHeader("Sec-Fetch-Site", "cross-site")

	client.Post("/webhooks/stripe", nil).AssertOK().AssertSee("no session").AssertHeaderMissing("Set-Cookie")
	client.Post("/api/webhooks/stripe", nil).AssertNotFound()
}
