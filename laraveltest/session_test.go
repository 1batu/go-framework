package laraveltest_test

import (
	"fmt"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/web"
)

func orders() laravel.Options {
	return laravel.Options{Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
		route.Post("/orders", func(r *web.Request) *web.Response {
			coupon, _ := session.Value[string](r.Session(), "coupon")
			r.Session().Forget("coupon")

			return web.Redirect("/orders").With("status", "Order placed with "+coupon)
		})
		route.Get("/cart", func(r *web.Request) *web.Response {
			items, _ := session.Value[int](r.Session(), "cart.items")
			coupon, _ := session.Value[string](r.Session(), "coupon")

			return web.Text(fmt.Sprintf("items=%d coupon=%s", items, coupon))
		})
		route.Post("/login", func(r *web.Request) *web.Response {
			r.Session().Regenerate()

			return web.NoContent()
		})
	}}}
}

func TestWithSessionStartsARequestWithSessionData(t *testing.T) {
	for _, encrypt := range []bool{false, true} {
		t.Run(fmt.Sprintf("encrypt=%v", encrypt), func(t *testing.T) {
			options := orders()
			options.Config = laraveltest.Config()
			options.Config.Session.Encrypt = encrypt
			client := laraveltest.New(t, options)

			client.WithSession(map[string]any{"coupon": "WELCOME10", "cart.items": 3}).
				Post("/orders", nil).
				AssertSessionHas("status", "Order placed with WELCOME10").
				AssertSessionMissing("coupon")

			client.Get("/cart").AssertSee("items=3 coupon=")
		})
	}
}

func TestWithSessionKeepsUpWhenTheSessionIsRegenerated(t *testing.T) {
	client := laraveltest.New(t, orders())

	client.WithSession(map[string]any{"coupon": "WELCOME10"})
	client.Post("/login", nil).AssertNoContent()

	client.Get("/cart").AssertSee("coupon=WELCOME10")
}
