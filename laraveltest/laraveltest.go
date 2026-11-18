// Package laraveltest builds an application for tests.
//
// [New] returns a client for the application that the given options
// describe, with a configuration made for tests in place of the
// environment and .env:
//
//	func TestWelcome(t *testing.T) {
//		client := laraveltest.New(t, bootstrap.Options())
//
//		client.Get("/").AssertOK().AssertSee("Laravel")
//	}
package laraveltest

import (
	"context"
	"log/slog"
	"net/http"
	"reflect"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/web"
	"github.com/laravel/go-framework/webtest"
)

// New returns a client that sends requests to the application that options
// describe. Each call builds a new application, so tests share no sessions
// or other state.
//
// Unless options sets them, the application uses [Config], gives its
// packages an empty environment, and logs to the test, so a failing test
// shows the errors its requests reported. Each of
// with, such as [RefreshDatabase], then changes the options.
//
// Each request returns once the background work it started has finished,
// so a test may assert on what the work did.
func New(t testing.TB, options laravel.Options, with ...Option) *Client {
	t.Helper()

	if options.Config == nil {
		options.Config = Config()
	}
	if options.Logger == nil {
		options.Logger = slog.New(web.LogHandler(slog.NewTextHandler(t.Output(), nil)))
	}
	if options.Env == nil {
		options.Env = config.NewEnv(nil)
	}
	seeds := seedingOf(t, options, with)
	seededOnce := false
	for _, option := range with {
		if _, ok := option.(refreshDatabase); ok {
			seededOnce = refresh(t, &options, seeds)
			continue
		}
		option.Install(t, &options)
	}
	var sessions sessionMiddleware
	options.Middleware = sessions.capture(options.Middleware)
	reported := &reports{}
	options.Errors.Report = reported.around(options.Errors.Report)

	app, err := laravel.New(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })

	client := &Client{Client: webtest.New(t, waitingHandler{t, app}), t: t, cfg: app.Config(), sessions: sessions, app: app, reported: reported}
	for _, option := range with {
		if option, ok := option.(afterBuild); ok {
			option.built(client)
		}
	}
	if seeds != nil && seeds.once != nil && !seededOnce {
		client.Seed(seeds.once.names...)
	}

	return client
}

// waitingHandler waits for the background work a request starts before it
// returns, so a test's assertions see what the work did.
type waitingHandler struct {
	t   testing.TB
	app *laravel.App
}

func (h waitingHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.app.ServeHTTP(w, r)

	timeout := h.app.Config().Server.ShutdownTimeout
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), timeout)
	defer cancel()
	if err := h.app.WaitBackground(ctx); err != nil {
		h.t.Errorf("the request's background work was still running after %s", timeout)
	}
}

// Env gives the application's own services and its packages these
// environment variables, in place of an empty environment, to test their
// settings:
//
//	client := laraveltest.New(t, options, laraveltest.Env(map[string]string{"SLACK_WEBHOOK_URL": "https://hooks.slack.com/services/T0/B0/x"}))
//
// Laravel's own settings still come from options.Config.
func Env(vars map[string]string) OptionFunc {
	return func(t testing.TB, options *laravel.Options) {
		options.Env = config.NewEnv(vars)
	}
}

// Queue makes the queue connection named name the default, in place of
// sync, so jobs wait in a real queue until the test runs a worker:
//
//	client := laraveltest.New(t, bootstrap.Options(), laraveltest.RefreshDatabase, laraveltest.Queue("database"))
//
// The test fails when config.Queue.Connections has no such connection.
func Queue(name string) OptionFunc {
	return func(t testing.TB, options *laravel.Options) {
		t.Helper()

		if _, ok := options.Config.Queue.Connections[name]; !ok {
			t.Fatalf("laraveltest: there's no queue connection named %s in config.Queue.Connections", name)
		}
		cfg := *options.Config
		cfg.Queue.Default = name
		options.Config = &cfg
	}
}

// Services changes the application's own services once options.Services
// has built them, before the application starts, to replace one with a
// fake:
//
//	client := laraveltest.New(t, bootstrap.Options(), laraveltest.Services(func(s *services.Services) {
//		s.Billing = fakeBilling{}
//	}))
//
// The test fails when the application builds no services of type S.
func Services[S any](change func(s *S)) OptionFunc {
	return func(t testing.TB, options *laravel.Options) {
		build := options.Services
		if build == nil {
			t.Fatalf("laraveltest: Services changes a %s, but the application's options build no services", reflect.TypeFor[S]())
		}
		options.Services = func(env *config.Env, app *laravel.App) any {
			built := build(env, app)
			s, ok := built.(*S)
			if !ok {
				t.Fatalf("laraveltest: Services changes a %s, but the application's services are a %T", reflect.TypeFor[S](), built)
			}
			change(s)

			return s
		}
	}
}

// Config returns the configuration of an application under test. It
// ignores the process's environment and .env, so a test behaves the same
// on every machine: the environment is testing, debug mode is on, the key
// is a new one, sessions and feature values are kept in memory, and
// passwords are hashed with bcrypt's fewest rounds, so tests that hash them
// stay fast.
//
// Change the result to test another setting:
//
//	options := bootstrap.Options()
//	options.Config = laraveltest.Config()
//	options.Config.App.Name = "Bookings"
//
//	client := laraveltest.New(t, options)
func Config() *config.Config {
	return config.FromEnv(config.NewEnv(map[string]string{
		"APP_ENV":        string(config.Testing),
		"APP_DEBUG":      "true",
		"APP_KEY":        crypt.GenerateKey(crypt.AES256CBC),
		"SESSION_DRIVER": "memory",
		"FEATURE_STORE":  "memory",
		"BCRYPT_ROUNDS":  "4",
	}))
}
