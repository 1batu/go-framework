package laravel_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/numeric"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
	"github.com/laravel/go-framework/webtest"
)

type signUp struct {
	Name     string      `json:"name"`
	Email    string      `json:"email"`
	Password string      `json:"password"`
	Avatar   *web.Upload `json:"avatar"`
}

func (signUp) Rules() validation.Rules {
	return validation.Rules{
		"name":     {rule.Required, rule.Max(20)},
		"email":    {rule.Required, rule.Email},
		"password": {rule.Required, rule.Min(8)},
		"avatar":   {rule.Image},
	}
}

func storeSignUp(r *web.Request) *web.Response {
	var form signUp
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	return web.Text("welcome " + form.Name)
}

// coupon is a form whose coupon service is down.
type coupon struct {
	Name string `json:"name"`
}

func (coupon) Rules() validation.Rules {
	down := rule.Func(func(context.Context, validation.Field) error {
		return errors.New("the coupon service is down")
	})

	return validation.Rules{"name": {down}}
}

func signUpRoutes() laravel.Routes {
	return laravel.Routes{
		Web: func(route *routing.Router, _ *config.Config) {
			route.Post("/sign-up", storeSignUp)
			route.Get("/flashed-errors", func(r *web.Request) *web.Response {
				return web.JSON(r.Session().ErrorBags())
			})
			route.Post("/login", func(r *web.Request) *web.Response {
				var form signUp
				if err := r.ValidateIn("login", &form); err != nil {
					return web.Fail(err)
				}
				return web.NoContent()
			})
			route.Post("/coupon", func(r *web.Request) *web.Response {
				var form coupon
				if err := r.Validate(&form); err != nil {
					return web.Fail(err)
				}
				return web.NoContent()
			})
		},
		API: func(route *routing.Router, _ *config.Config) {
			route.Post("/sign-up", storeSignUp)
		},
	}
}

func TestAnInvalidFormGoesBackWithItsErrorsAndInput(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Routes: signUpRoutes()}).WithHeader("Referer", "http://localhost/sign-up")

	client.Post("/sign-up", url.Values{"name": {"Taylor"}, "email": {"taylor@"}, "password": {"short"}}).
		AssertRedirect("/sign-up").
		AssertInvalid("email", "password").
		AssertValid("name").
		AssertSessionHas("_old_input.email", "taylor@").
		AssertSessionMissing("_old_input.password")

	client.Get("/flashed-errors").AssertJSON(map[string]any{"default": map[string]any{
		"email":    []string{"The email field must be a valid email address."},
		"password": []string{"The password field must be at least 8 characters."},
	}})
}

func TestAValidFormReachesTheHandlerWithItsInputBound(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Routes: signUpRoutes()})

	client.Post("/sign-up", url.Values{"name": {"Taylor"}, "email": {"taylor@example.com"}, "password": {"secret-password"}}).
		AssertOK().
		AssertValid().
		AssertSee("welcome Taylor")
}

func TestARequestThatExpectsJSONGetsA422(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Routes: signUpRoutes()})

	for _, path := range []string{"/sign-up", "/api/sign-up"} {
		client.PostJSON(path, map[string]any{"name": "", "email": "taylor@example.com", "password": 12345678}).
			AssertStatus(http.StatusUnprocessableEntity).
			AssertInvalid("name", "password").
			AssertJSONPath("message", "The name field is required. (and 1 more error)").
			AssertJSONPath("errors.password", []string{"The password field must be a string."})
	}
}

func TestFileRulesJudgeTheUploadsBytes(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Routes: signUpRoutes()})
	fields := url.Values{"name": {"Taylor"}, "email": {"taylor@example.com"}, "password": {"secret-password"}}

	client.Upload("/api/sign-up", fields, webtest.File{Field: "avatar", Name: "avatar.png", Content: []byte("not an image")}).
		AssertInvalid("avatar").
		AssertJSONPath("errors.avatar", []string{"The avatar field must be an image."})

	gif := []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
	client.Upload("/api/sign-up", fields, webtest.File{Field: "avatar", Name: "avatar.txt", Content: gif}).AssertOK()
}

func TestAFormMayPutItsErrorsInANamedBag(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Routes: signUpRoutes()})

	client.Post("/login", url.Values{}).
		AssertRedirect("/").
		AssertInvalidIn("login", "name", "email", "password").
		AssertValid()

	client.Get("/flashed-errors").AssertJSON(map[string]any{"login": map[string]any{
		"name":     []string{"The name field is required."},
		"email":    []string{"The email field is required."},
		"password": []string{"The password field is required."},
	}})
}

func TestARuleThatCantDecideIsAServerError(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Routes: signUpRoutes()})

	client.Post("/coupon", url.Values{"name": {"SAVE10"}}).AssertStatus(http.StatusInternalServerError)
}

type pricing struct {
	Price numeric.Decimal  `json:"price"`
	Tip   *numeric.Decimal `json:"tip"`
}

func (pricing) Rules() validation.Rules {
	return validation.Rules{
		"price": {rule.Required, rule.Min(1), rule.Max(100)},
		"tip":   {rule.Max(10)},
	}
}

func TestDecimalFieldsAreValidatedAsNumbers(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
		route.Post("/prices", func(r *web.Request) *web.Response {
			var form pricing
			if err := r.Validate(&form); err != nil {
				return web.Fail(err)
			}
			return web.Text(form.Price.String())
		})
	}}})

	client.PostJSON("/api/prices", map[string]any{"price": 19.99}).AssertOK().AssertSee("19.99")
	client.Post("/api/prices", url.Values{"price": {"19.90"}}).AssertOK().AssertSee("19.90")

	client.PostJSON("/api/prices", map[string]any{"price": "150", "tip": 12.5}).
		AssertJSONPath("errors.price", []string{"The price field must not be greater than 100."}).
		AssertJSONPath("errors.tip", []string{"The tip field must not be greater than 10."})
	client.Post("/api/prices", url.Values{"price": {"0.5"}}).
		AssertJSONPath("errors.price", []string{"The price field must be at least 1."})
	client.Post("/api/prices", url.Values{"price": {"abc"}}).
		AssertJSONPath("errors.price", []string{"The price field must be a number."})
}
