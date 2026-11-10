// Package laravel builds a Laravel application: an [http.Handler] made of
// your routes, Laravel's default middleware, and your configuration.
//
// An application describes itself with [Options], and main runs it:
//
//	func main() {
//		laravel.Run(laravel.Options{
//			Routes: laravel.Routes{Web: routes.Web, API: routes.API, Health: "/up"},
//		})
//	}
//
// [Run] reads the command from the command line: serve, which is the default,
// route:list, or key:generate. The application is also a plain handler, so
// [http.Server] and [net/http/httptest] take it as it is.
package laravel

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/csrf"
	"github.com/laravel/go-framework/internal/console"
	"github.com/laravel/go-framework/middleware"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/web"
)

// Version is the framework's version.
const Version = "0.1.0"

// Options describe an application. Every field is optional.
type Options struct {
	// Config is the application's configuration. Nil loads it from the
	// environment and the .env file in the application's root directory.
	Config *config.Config
	// Routes are the application's routes.
	Routes Routes
	// Middleware changes the middleware the application runs. It receives
	// Laravel's defaults.
	Middleware func(m *Middleware, cfg *config.Config)
	// Errors customizes how errors are reported and rendered.
	Errors web.Errors
	// Logger receives the request log and reported errors. Nil logs to
	// standard error as LOG_LEVEL and LOG_FORMAT say.
	Logger *slog.Logger
	// Views holds the views, such as an embed.FS for a binary that carries
	// its own. Nil reads them from resources/views in the base path.
	Views fs.FS
	// ViewFuncs are functions of your own that every view may call.
	ViewFuncs template.FuncMap
}

// Routes are an application's routes.
type Routes struct {
	// Web registers the routes that browsers visit. They run the web
	// middleware: encrypted cookies, sessions, and CSRF protection.
	Web func(route *routing.Router)
	// API registers the stateless routes, under /api. They run the API
	// middleware and answer errors as JSON.
	API func(route *routing.Router)
	// Health is the path of the health check, such as /up. It answers
	// without running any middleware. Empty means there is none.
	Health string
}

// An App is a Laravel application. It answers requests as an
// [http.Handler], and [App.Run] runs its commands.
type App struct {
	kernel *web.Kernel
	router *routing.Router
	logger *slog.Logger
	// root is the directory that holds the .env file.
	root string

	stop func()
}

// New returns the application that options describe. It fails when the
// configuration is invalid or the routes can't work together, and the
// error lists every problem.
func New(options Options) (*App, error) {
	root, err := rootPath()
	if err != nil {
		return nil, err
	}

	cfg, envErr := loadConfig(options.Config, root)
	m, sessionsErr := newMiddleware(cfg, options.Middleware)
	proxies, proxiesErr := web.ParseProxies(m.Proxies...)

	router := routing.New()
	if options.Routes.Web != nil {
		router.Middleware(m.Web...).Group(options.Routes.Web)
	}
	if options.Routes.API != nil {
		api := router.Prefix("/api").Middleware(m.API...).JSON()
		api.Group(options.Routes.API)
		// A path under /api that matches no route is a JSON 404, as the
		// errors of matched API routes are. A fallback of the app's own
		// comes first.
		api.Fallback(notFound)
	}

	public := filepath.Join(cfg.App.BasePath, "public")
	router.Static(public)

	health := options.Routes.Health
	if health != "" {
		health = "/" + strings.Trim(health, "/")
	}

	handler, routesErr := router.Handler()
	if err := errors.Join(envErr, sessionsErr, proxiesErr, routesErr, hiddenByHealth(router, health)); err != nil {
		return nil, err
	}

	logger := options.Logger
	if logger == nil {
		logger = newLogger(cfg)
	}

	views := options.Views
	if views == nil {
		views = os.DirFS(filepath.Join(cfg.App.BasePath, "resources", "views"))
	}

	stop := make(chan struct{})

	return &App{
		kernel: &web.Kernel{
			Config:  cfg,
			Handler: handler.Through(m.Global...),
			Errors:  options.Errors,
			Logger:  logger,
			Proxies: proxies,
			Health:  health,
			Routes:  router.Lookup,
			Public:  public,
			Stop:    stop,

			Views:     views,
			ViewFuncs: options.ViewFuncs,
		},
		router: router,
		logger: logger,
		root:   root,
		stop:   sync.OnceFunc(func() { close(stop) }),
	}, nil
}

// ServeHTTP answers a request.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.kernel.ServeHTTP(w, r)
}

// Config returns the application's configuration.
func (a *App) Config() *config.Config {
	return a.kernel.Config
}

// URLs returns a generator for URLs rooted at the application's URL,
// APP_URL, for code that runs outside a request, such as a command:
//
//	link, err := app.URLs().SignedRoute("unsubscribe", urls.Params{"user": 7})
func (a *App) URLs() *urls.Generator {
	return a.kernel.URLs()
}

// Routes returns the application's routes, in the order they were
// registered.
func (a *App) Routes() []web.Route {
	return a.router.Routes()
}

// hiddenByHealth reports the routes that the health check answers in place
// of, since it runs before routing.
func hiddenByHealth(router *routing.Router, health string) error {
	var hidden []error
	for _, route := range router.Routes() {
		methods := strings.Join(route.Methods, "|")
		answersGet := methods == "" || slices.Contains(route.Methods, http.MethodGet) || slices.Contains(route.Methods, http.MethodHead)
		if route.URI == health && answersGet {
			hidden = append(hidden, fmt.Errorf("laravel: %s %s can't be reached, since the health check answers %s: give one of them another path", cmp.Or(methods, "ANY"), health, health))
		}
	}

	return errors.Join(hidden...)
}

func notFound(*web.Request) *web.Response {
	return web.Abort(http.StatusNotFound)
}

// rootPath returns the application's root directory, which holds .env: the
// directory of the go.mod at or above the working directory, or the working
// directory when there is none, as on a server that has only the binary.
func rootPath() (string, error) {
	working, err := os.Getwd()
	if err != nil {
		return "", err
	}

	// Tests run in their package's directory, not the application's.
	for dir := working; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		if dir == filepath.Dir(dir) {
			return working, nil
		}
	}
}

// loadConfig returns a copy of the given configuration, or the one the
// environment describes, with an absolute base path. The error lists the
// environment's invalid variables, which keep their defaults.
func loadConfig(given *config.Config, root string) (*config.Config, error) {
	cfg, err := given, error(nil)
	if given == nil {
		env := config.ReadEnv(root)
		cfg, err = config.FromEnv(env), env.Err()
	}

	own := *cfg
	if !filepath.IsAbs(own.App.BasePath) {
		own.App.BasePath = filepath.Join(root, own.App.BasePath)
	}

	return &own, err
}

func newLogger(cfg *config.Config) *slog.Logger {
	options := &slog.HandlerOptions{Level: cfg.Log.Level}

	var handler slog.Handler = slog.NewTextHandler(os.Stderr, options)
	switch {
	case cfg.Log.Format == "json":
		handler = slog.NewJSONHandler(os.Stderr, options)
	case cfg.App.Env == config.Local:
		handler = requestLines{handler, os.Stderr, console.Detect(os.Stderr)}
	}

	return slog.New(web.LogHandler(handler))
}

// requestLines writes the request log as short lines, such as
// GET /users/7  200  1.5ms, and passes every other record to the handler
// it wraps.
type requestLines struct {
	slog.Handler
	w      io.Writer
	colors console.Colors
}

func (h requestLines) Handle(ctx context.Context, record slog.Record) error {
	// The message is METHOD PATH STATUS, and a path may hold spaces.
	method, rest, _ := strings.Cut(record.Message, " ")
	path := rest[:max(strings.LastIndexByte(rest, ' '), 0)]

	status, duration := int64(0), -1.0
	record.Attrs(func(attr slog.Attr) bool {
		switch value := attr.Value; {
		case attr.Key == "status" && value.Kind() == slog.KindInt64:
			status = value.Int64()
		case attr.Key == "duration_ms" && value.Kind() == slog.KindFloat64:
			duration = value.Float64()
		}

		return true
	})
	if record.Level > slog.LevelInfo || status == 0 || duration < 0 || path == "" {
		return h.Handler.Handle(ctx, record)
	}

	tone := map[int64]console.Tone{2: console.Success, 3: console.Info, 4: console.Warning, 5: console.Error}[status/100]
	elapsed := console.Elapsed(time.Duration(duration * float64(time.Millisecond)))
	line := fmt.Sprintf("%s %s  %s  %s\n",
		console.Accent.Paint(fmt.Sprintf("%-7s", method), h.colors),
		path,
		tone.Paint(strconv.FormatInt(status, 10), h.colors),
		console.Muted.Paint(elapsed, h.colors),
	)
	_, err := io.WriteString(h.w, line)

	return err
}

func (h requestLines) WithAttrs(attrs []slog.Attr) slog.Handler {
	return requestLines{h.Handler.WithAttrs(attrs), h.w, h.colors}
}

// WithGroup returns the wrapped handler's group, since the request log's
// attributes would be in it.
func (h requestLines) WithGroup(name string) slog.Handler {
	return h.Handler.WithGroup(name)
}

// Middleware is the middleware an application runs, apart from what its
// routes add. [Options.Middleware] receives Laravel's defaults and changes
// them:
//
//	Middleware: func(m *laravel.Middleware, cfg *config.Config) {
//		m.Web.Append(web.MiddlewareFunc(shareLocale))
//		m.Replace(csrf.Protect{Except: []string{"webhooks/*"}})
//		m.Proxies = []string{"10.0.0.0/8"}
//	},
type Middleware struct {
	// Global runs on every request, before routing.
	Global web.Stack
	// Web runs on the routes of [Routes.Web].
	Web web.Stack
	// API runs on the routes of [Routes.API].
	API web.Stack
	// Proxies are the addresses and networks of the proxies whose
	// X-Forwarded-* headers are believed, such as 10.0.0.0/8. A * trusts
	// every proxy. On Laravel Cloud the default is *.
	Proxies []string
}

// Replace swaps the middleware of the same type as replacement for it,
// wherever it runs, keeping its place.
func (m *Middleware) Replace(replacement web.Middleware) {
	m.Global.Replace(replacement)
	m.Web.Replace(replacement)
	m.API.Replace(replacement)
}

// Remove takes every middleware of the same type as one of the given out,
// wherever it runs.
func (m *Middleware) Remove(middleware ...web.Middleware) {
	m.Global.Remove(middleware...)
	m.Web.Remove(middleware...)
	m.API.Remove(middleware...)
}

// newMiddleware returns Laravel's default middleware as the Middleware
// option changes it.
func newMiddleware(cfg *config.Config, change func(m *Middleware, cfg *config.Config)) (*Middleware, error) {
	store, err := sessionStore(cfg)
	m := &Middleware{
		Global: web.Stack{
			middleware.TrustHosts{},
			middleware.HandleCORS{},
			middleware.SpoofMethods{},
			middleware.TrimStrings{},
			middleware.ConvertEmptyStrings{},
		},
		Web: web.Stack{
			middleware.EncryptCookies{},
			middleware.StartSession{Store: store},
			csrf.Protect{},
		},
	}
	if cfg.App.Cloud {
		m.Proxies = []string{"*"}
	}

	if change != nil {
		change(m, cfg)
	}
	// An unknown driver is fine once the app has replaced StartSession
	// with one that has its own store.
	if !keepsCookieSessions(m) {
		err = nil
	}

	return m, err
}

// sessionStore returns the store SESSION_DRIVER names. Nil is the cookie
// driver, which keeps each session in its own cookie.
func sessionStore(cfg *config.Config) (session.Store, error) {
	switch driver := cfg.Session.Driver; driver {
	case "cookie":
		return nil, nil
	case "file":
		dir := filepath.Join(cfg.App.BasePath, "storage", "framework", "sessions")

		return session.NewFileStore(dir, cfg.Session.Lifetime), nil
	case "memory":
		return session.NewMemoryStore(cfg.Session.Lifetime), nil
	default:
		return nil, fmt.Errorf("laravel: SESSION_DRIVER is set to %q, which isn't a session driver: use cookie, file, or memory, or replace the StartSession middleware with one that has your store", driver)
	}
}

// keepsCookieSessions reports whether the middleware still has a
// StartSession without a store, which keeps each session in a cookie.
func keepsCookieSessions(m *Middleware) bool {
	return slices.ContainsFunc(slices.Concat(m.Global, m.Web, m.API), func(mw web.Middleware) bool {
		switch start := mw.(type) {
		case middleware.StartSession:
			return start.Store == nil
		case *middleware.StartSession:
			return start.Store == nil
		}

		return false
	})
}
