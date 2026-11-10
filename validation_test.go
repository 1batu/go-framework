package laravel_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/laraveltest"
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

func storeSignUp(r *web.Request) (*web.Response, error) {
	var form signUp
	if err := r.Validate(&form); err != nil {
		return nil, err
	}

	return web.Text("welcome " + form.Name), nil
}

func signUpRoutes() laravel.Routes {
	return laravel.Routes{
		Web: func(route *routing.Router) {
			route.Post("/sign-up", storeSignUp)
			route.Post("/login", func(r *web.Request) (*web.Response, error) {
				var form signUp
				if err := r.ValidateIn("login", &form); err != nil {
					return nil, err
				}
				return web.NoContent(), nil
			})
			route.Post("/coupon", func(r *web.Request) (*web.Response, error) {
				var form struct {
					Name string `json:"name"`
				}
				down := rule.Func(func(context.Context, validation.Field) error {
					return errors.New("the coupon service is down")
				})
				if err := r.Validate(&form, validation.Rules{"name": {down}}); err != nil {
					return nil, err
				}
				return web.NoContent(), nil
			})
		},
		API: func(route *routing.Router) {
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
		AssertSessionHas("errors.default.email", []string{"The email field must be a valid email address."}).
		AssertSessionHas("_old_input.email", "taylor@").
		AssertSessionMissing("_old_input.password")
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
		AssertSessionHas("errors.login.email", []string{"The email field is required."}).
		AssertSessionMissing("errors.default")
}

func TestARuleThatCantDecideIsAServerError(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Routes: signUpRoutes()})

	client.Post("/coupon", url.Values{"name": {"SAVE10"}}).AssertStatus(http.StatusInternalServerError)
}
