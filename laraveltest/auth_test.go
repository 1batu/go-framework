package laraveltest_test

import (
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/internal/testviews"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

func TestRequestOptionsKeepTheApplicationsClient(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
		route.Get("/whoami", func(r *web.Request) *web.Response {
			theme, _ := r.Cookie("theme")
			name := "guest"
			if member := auth.User[testviews.Member](r); member != nil {
				name = member.Name
			}

			return web.Text(name + " " + r.IP() + " " + r.Header.Get("X-Team") + " " + r.Referer() + " " + r.BearerToken() + " " + theme.Value)
		}).Middleware(auth.Session[testviews.Member]{})
	}}})
	taylor := &testviews.Member{ID: 1, Name: "Taylor"}

	client.WithIP("203.0.113.7").
		WithHeader("X-Team", "acme").
		From("/teams").
		WithToken("tok_123").
		WithCookie("theme", "dark").
		ActingAs(taylor).
		Get("/whoami").
		AssertOK().
		AssertSee("Taylor 203.0.113.7 acme /teams tok_123 dark")
}
