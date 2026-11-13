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
// [Run] reads the command from the command line, such as serve, which is the
// default, migrate, or one of the application's own [Command] values. The
// application is also a plain handler, so [http.Server] and
// [net/http/httptest] take it as it is.
package laravel

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"go.opentelemetry.io/otel/trace"

	"github.com/laravel/go-framework/broadcast"
	"github.com/laravel/go-framework/cache"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/event"
	"github.com/laravel/go-framework/feature"
	"github.com/laravel/go-framework/hash"
	"github.com/laravel/go-framework/head"
	"github.com/laravel/go-framework/httpclient"
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/middleware"
	"github.com/laravel/go-framework/notification"
	"github.com/laravel/go-framework/process"
	"github.com/laravel/go-framework/queue"
	"github.com/laravel/go-framework/redis"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/schedule"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/storage"
	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/web"
)

// Version is the framework's version.
const Version = "0.1.0"

// Options describe an application. Every field is optional.
type Options struct {
	// Config is the application's configuration. Nil loads it from Env.
	Config *config.Config
	// Env is the environment that Laravel reads its configuration from when
	// Config is nil, and that packages read their own settings from. Nil
	// reads the process's environment and the .env file in the
	// application's root directory.
	Env *config.Env
	// Packages are the packages the application installs, which add their
	// routes, middleware, assets, migrations, and commands. Each
	// registers in order, before the rest of these options apply, so the
	// application has the last word.
	Packages []Package
	// Routes are the application's routes.
	Routes Routes
	// Middleware changes the middleware the application runs. It receives
	// Laravel's defaults.
	Middleware func(m *Middleware, cfg *config.Config)
	// Errors customizes how errors are reported and rendered.
	Errors web.Errors
	// Head is the head metadata every page starts from, such as a
	// description and social tags. See package head.
	Head head.Config
	// Logger receives the request log and reported errors. Nil logs to
	// the channels that LOG_CHANNEL lists, as config.Log describes.
	//
	// The request log has one info line per request, with its status and
	// duration. A request whose client left before the response was ready
	// shows nginx's status 499, which no client receives.
	Logger *slog.Logger
	// Drivers are the database drivers the application may connect with,
	// such as postgres.Driver. DATABASE_URL's scheme picks one.
	Drivers []db.Driver
	// Cache is the store the cache keeps its values in, such as a store of
	// your own. Nil uses the store that CACHE_STORE names.
	Cache cache.Store
	// Migrations are the application's migrations, which the migrate
	// commands run. The skeleton lists them in database/migrations.
	Migrations []db.Migration
	// Seeders are the application's seeders, which db:seed runs in order.
	// The skeleton lists them in database/seeders.
	Seeders []Seeder
	// Commands are the application's own commands, which it runs by name
	// as it runs migrate. One with the same name as a package's command
	// replaces it.
	Commands []Command
	// DB is the application's database, which [App.Close] closes. Nil
	// opens the one DATABASE_URL names. laraveltest.RefreshDatabase sets it
	// to a test's transaction.
	DB *db.DB
	// Morphs are a value of each model that a polymorphic relationship's
	// type column may name, such as models.Post{}, so a morph_to
	// relationship can find a model's type by its morph name.
	Morphs []any

	// Listeners are the application's event listeners, which run when it
	// dispatches their events. The skeleton lists them in listeners.All.
	// Each runs after the listeners that packages register.
	Listeners []Listener
	// EventFake records the events the application dispatches in place of
	// running their listeners, in tests. eventtest.Fake sets it.
	EventFake event.Fake
	// Features are the application's feature flags, which r.Features()
	// checks and feature:purge keeps when it's given --except-defined. The
	// skeleton lists them in features.All.
	Features []feature.Definition
	// FeatureStore is the store that feature values are kept in, such as a
	// Redis store of your own. Nil uses the store that FEATURE_STORE names.
	FeatureStore feature.Store
	// Broadcast publishes every broadcast in place of the connections in
	// config.Broadcasting, such as a broadcasttest.Fake. Subscriptions to
	// private and presence channels are still authorized with the
	// configured connection's credentials.
	Broadcast broadcast.Connection
	// Mailers are the application's own mailers, by name, such as a
	// transport for another provider. MAIL_MAILER may name one, and one
	// with the name of a built-in mailer, such as smtp, replaces it.
	Mailers map[string]mail.Transport
	// Mail is the transport that sends every email, in place of every
	// mailer, such as a mailtest.Fake that records them. Nil sends through
	// the mailer that MAIL_MAILER names.
	Mail mail.Transport
	// Jobs are a value of each job and callback type the application
	// dispatches, such as jobs.ProcessPodcast{}, so a worker can find a
	// job's type by its name. The skeleton lists them in jobs.All.
	Jobs []any
	// Services builds the application's own services, such as the clients
	// of the APIs it calls, which [App.Services] and r.Services() return.
	// [New] calls it once, after the application's own services exist, with
	// the application's environment, so a service may hold the
	// application's HTTP client. The skeleton builds them in package
	// services and passes the constructor through [BuildServices], and its
	// services.From returns them as their own type, so a handler, job,
	// command, or listener reaches them as services.From(r) or
	// services.From(app). Tests build the same services from the test's
	// environment, and laraveltest.Services replaces one.
	Services func(env *config.Env, app *App) any
	// QueueConnections add queue connections, or replace the ones in
	// config.Queue.Connections, by name, such as a connection with a
	// driver of your own.
	QueueConnections map[string]queue.Connection
	// QueueFake records dispatched jobs in place of pushing them, as
	// queuetest.Fake sets it.
	QueueFake queue.Recorder

	// NotificationChannels are notification channels of the application's
	// own, such as one for Discord, alongside those its packages add. See
	// [notification.NewChannel].
	NotificationChannels []notification.Channel
	// Notifications receives every notification in place of its channels,
	// as notificationtest.Fake does in tests. Nil sends them.
	Notifications notification.Recorder

	// HTTP configures the application's HTTP client, which r.HTTP() and
	// app.HTTP() return. It receives Laravel's client, and returns the one
	// the application uses, such as one with a shorter timeout or hooks.
	// Start from the client it receives, so fakes still answer its
	// requests in tests.
	HTTP func(client *httpclient.Client) *httpclient.Client
	// HTTPFake answers the application's outgoing HTTP requests in place
	// of the network, as httpclienttest.Fake does in tests.
	HTTPFake httpclient.Fake
	// ProcessFake answers the application's processes in place of running
	// them, as processtest.Fake does in tests.
	ProcessFake process.Fake

	// Ticks run at an interval inside each server process, alongside the
	// ticks that packages add. Only the serve command runs them.
	Ticks []Tick
	// Schedule defines the application's scheduled tasks, after those that
	// packages define. It runs once the application is built, so its tasks
	// may use app. The skeleton defines it in commands.Schedule.
	Schedule func(s *schedule.Schedule, app *App)

	// TracerProvider exports the application's traces in place of the OTLP
	// exporter that the OTEL_* variables configure, such as an
	// OpenTelemetry SDK provider with an exporter of your own. [App.Close]
	// shuts it down when it has a Shutdown method. See package tracing.
	TracerProvider trace.TracerProvider
}

// Routes are an application's routes.
type Routes struct {
	// Web registers the routes that browsers visit. They run the web
	// middleware: encrypted cookies, sessions, and CSRF protection. It
	// receives the application's configuration, so some routes may be
	// registered only in some environments.
	Web func(route *routing.Router, cfg *config.Config)
	// API registers the stateless routes, under /api. They run the API
	// middleware and answer errors as JSON. A path under /api that matches
	// no route answers with a JSON 404. It receives the configuration as
	// Web does.
	API func(route *routing.Router, cfg *config.Config)
	// Health is the path of the health check, such as /up. It answers GET
	// requests with a 200 before any middleware runs, on any host, and logs
	// them at the debug level. A GET route at the same path could never run,
	// so it's an error when the application starts. Empty means there is
	// none.
	Health string

	// Channels authorizes subscriptions to the application's private and
	// presence channels. Browsers ask at POST /broadcasting/auth, which
	// runs the web middleware.
	Channels func(channel *routing.Channels)
}

// An App is a Laravel application. It answers requests as an
// [http.Handler], and [App.Run] runs its commands.
type App struct {
	kernel *web.Kernel
	router *routing.Router
	// root is the directory that holds the .env file.
	root string

	migrations  []db.Migration
	seeders     []Seeder
	drivers     []db.Driver
	ownCommands []Command

	stop func()
	// logs are the daily log channel's files, or nil.
	logs *dailyFiles

	ticks    []Tick
	schedule *schedule.Schedule
	// background is the work that Background and r.Background start.
	background group

	// tracer starts the spans of commands, or is nil when the application
	// exports no traces. stopTracing exports the spans still waiting.
	tracer      trace.Tracer
	stopTracing func(ctx context.Context) error
}

// New returns the application that options describe. It fails when the
// configuration is invalid or the routes can't work together, and the
// error lists every problem.
func New(options Options) (*App, error) {
	// Listeners take the application, so they're bound to it before it's
	// built.
	app := new(App)
	root := config.Root()
	cfg, env, packages, prepareErr := prepare(options, root)

	logger := options.Logger
	var logs *dailyFiles
	var loggerErr error
	if logger == nil {
		logger, logs, loggerErr = newLogger(cfg)
	}

	conn, dbErr := options.DB, error(nil)
	if conn == nil && cfg.Database.URL != "" {
		if conn, dbErr = openDatabase(cfg, logger, options.Drivers); dbErr != nil {
			conn = db.Unavailable(dbErr)
		}
	}

	connections, connectionsErr := openConnections(cfg, logger, options.Drivers)

	cacheConn, cacheConnErr := storeConnection(conn, connections, "DB_CACHE_CONNECTION", cfg.Cache.Connection)
	redisConnections := redis.New(cfg.Redis)
	appCache, cacheErr := cacheStore(cfg, cacheConn, redisConnections, options.Cache)
	sessionConn, sessionConnErr := storeConnection(conn, connections, "SESSION_CONNECTION", cfg.Session.Connection)
	m, sessionsErr := newMiddleware(cfg, sessionConn, redisConnections, packages.middleware, options.Middleware)
	featureConn, featureConnErr := storeConnection(conn, connections, "DB_FEATURE_CONNECTION", cfg.Features.Connection)
	appFeatures, featuresErr := newFeatures(cfg, featureConn, slices.Concat(packages.features, options.Features), options.FeatureStore)
	disks, storageErr := storage.New(cfg.Filesystems, cfg.App.BasePath, logger)
	if conn == nil {
		conn = db.Unavailable(errNoDatabase)
	}
	// Broadcasting listens first, so browsers hear of an event before slow
	// listeners run. A failed broadcast doesn't stop them: a WebSocket push
	// mustn't cost the email another listener sends.
	broadcaster, broadcastErr := newBroadcaster(cfg, logger, app, options.Broadcast)
	listeners := slices.Concat(packages.listeners, options.Listeners)
	events := event.New(append([]event.Listener{event.Listen(broadcaster.Event).ContinueOnError()}, bind(app, listeners)...), options.EventFake)
	encrypter, _ := crypt.New(cfg.App.Key, cfg.App.Cipher, cfg.App.PreviousKeys...)
	conn = conn.WithEvents(events).WithEncrypter(encrypter).WithMorphs(options.Morphs...)
	for name, other := range connections {
		connections[name] = other.WithEvents(events).WithEncrypter(encrypter).WithMorphs(options.Morphs...)
	}
	proxies, proxiesErr := web.ParseProxies(m.Proxies...)

	router := routing.New()
	webRoutes, apiRoutes := slices.Clone(packages.web), slices.Clone(packages.api)
	if options.Routes.Web != nil {
		webRoutes = append(webRoutes, options.Routes.Web)
	}
	if options.Routes.API != nil {
		apiRoutes = append(apiRoutes, options.Routes.API)
	}
	if len(webRoutes) > 0 {
		group := router.Middleware(m.Web...)
		for _, routes := range webRoutes {
			routes(group, cfg)
		}
	}
	if len(apiRoutes) > 0 {
		api := router.Prefix("/api").Middleware(m.API...).JSON()
		for _, routes := range apiRoutes {
			routes(api, cfg)
		}
		// A path under /api that matches no route is a JSON 404, as the
		// errors of matched API routes are. A fallback of the app's own
		// comes first.
		api.Fallback(notFound)
	}

	channelRoutes := slices.Clone(packages.channels)
	if options.Routes.Channels != nil {
		channelRoutes = append(channelRoutes, options.Routes.Channels)
	}
	if len(channelRoutes) > 0 {
		channels := &routing.Channels{}
		for _, routes := range channelRoutes {
			routes(channels)
		}
		router.Middleware(m.Web...).Post("/broadcasting/auth", channels.Authorize)
	}
	mountDisks(router, cfg.Filesystems)

	public := cfg.App.PublicPath()
	router.Static(public)
	for namespace, files := range packages.assets {
		router.Assets(namespace, files)
	}

	// Only the names of Laravel's commands are needed here.
	builtIn := (&App{}).commands("")
	ownCommands, commandsErr := checkCommands(packages.commands, options.Commands, builtIn)

	health := options.Routes.Health
	if health != "" {
		health = "/" + strings.Trim(health, "/")
	}

	handler, routesErr := router.Handler()
	jobQueue, queueErr := newQueue(cfg, conn, connections, redisConnections, appCache, logger, app, slices.Concat([]any{deliverBroadcast{}, deliverMail{}, deliverNotification{}}, packages.jobs, options.Jobs, queuedJobs(listeners)), packages.queueConnections, options)
	listenersErr := checkListeners(listeners, jobQueue)
	mailer, mailErr := newMailer(cfg, logger, router, disks, app, packages.mailers, options)
	notifier, notifierErr := notification.New(notification.Options{
		Mailer:   mailer,
		Channels: slices.Concat(packages.notificationChannels, options.NotificationChannels),
		Recorder: options.Notifications,
		Queue:    app.queueNotification,
	})
	httpClient := httpclient.New(httpclient.Options{BasePath: cfg.App.BasePath, Logger: logger, UserAgent: "Laravel-Go/" + Version, Fake: options.HTTPFake})
	if options.HTTP != nil {
		httpClient = options.HTTP(httpClient)
	}
	ticks := slices.Concat(packages.ticks, options.Ticks)
	ticksErr := checkTicks(ticks)
	if err := errors.Join(ticksErr, prepareErr, loggerErr, dbErr, connectionsErr, cacheConnErr, cacheErr, sessionConnErr, sessionsErr, proxiesErr, routesErr, hiddenByHealth(router, health), commandsErr, featureConnErr, featuresErr, broadcastErr, storageErr, mailErr, queueErr, notifierErr, listenersErr, checkQueueConnections(cfg, jobQueue)); err != nil {
		_ = conn.Close()
		for _, other := range connections {
			_ = other.Close()
		}
		_ = redisConnections.Close()
		return nil, err
	}

	stop := make(chan struct{})

	*app = App{
		kernel: &web.Kernel{
			Config:    cfg,
			Handler:   handler.Through(m.Global...),
			Errors:    options.Errors,
			Head:      options.Head,
			Logger:    logger,
			Proxies:   proxies,
			Health:    health,
			Routes:    router.Lookup,
			AssetHash: router.AssetHash,
			Public:    public,
			Stop:      stop,

			DB:          conn,
			Connections: connections,
			Redis:       redisConnections,
			Cache:       appCache,

			Features:  appFeatures,
			Broadcast: broadcaster,
			Storage:   disks,
			Mailer:    mailer,
			Queue:     jobQueue,
			Notifier:  notifier,
			HTTP:      httpClient,
			Process:   process.New(process.Options{BasePath: cfg.App.BasePath, Logger: logger, Fake: options.ProcessFake}),

			PackageServices: packages.services,

			Background: app.background.start,
		},
		router: router,
		root:   root,

		migrations:  slices.Concat(packages.migrations, options.Migrations),
		seeders:     seeders(packages.seeders, options.Seeders),
		drivers:     options.Drivers,
		ownCommands: ownCommands,

		stop: sync.OnceFunc(func() { close(stop) }),
		logs: logs,

		ticks: ticks,
	}
	if err := app.startTracing(cfg, logger, options.TracerProvider); err != nil {
		_ = app.Close()
		return nil, err
	}
	if options.Services != nil {
		if env == nil {
			env = config.NewEnv(nil)
		}
		// The environment's problems before now stopped New above, so any
		// problem now is a variable that the services read.
		app.kernel.Services = options.Services(env, app)
		if err := env.Err(); err != nil {
			_ = app.Close()
			return nil, err
		}
	}
	if err := app.buildSchedule(append(packages.schedules, options.Schedule)...); err != nil {
		_ = app.Close()
		return nil, err
	}

	return app, nil
}

// ServeHTTP answers a request.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.kernel.ServeHTTP(w, r)
}

// Config returns the application's configuration. Code that has a context,
// such as a handler, a job, or a command, uses config.From(ctx).
func (a *App) Config() *config.Config {
	return a.kernel.Config
}

// Context returns a copy of ctx that carries the application, for code
// that holds the application but runs outside a request, a job, or a
// command, such as a main of your own:
//
//	ctx := app.Context(context.Background())
//	name := config.From(ctx).App.Name
//
// Requests, jobs, listeners, commands, scheduled tasks, ticks, and seeders
// receive a context that carries it already.
func (a *App) Context(ctx context.Context) context.Context {
	return a.kernel.Context(ctx)
}

// DB returns the application's database, for code that runs outside a
// request, such as a command. Handlers use [web.Request.DB].
func (a *App) DB() *db.DB {
	return a.kernel.DB
}

// Connection returns the database connection named name, for code that
// runs outside a request, such as a command. Handlers use
// [web.Request.Connection]. It panics when config.Database.Connections has
// no connection named name.
func (a *App) Connection(name string) *db.DB {
	return a.kernel.Connection(name)
}

// Redis returns the client of the application's Redis connection named
// name, for code that runs outside a request, such as a command or a job.
// Handlers use [web.Request.Redis]. It panics when config.Redis.Connections
// has no connection named name, or when the connection's URL is invalid.
func (a *App) Redis(name string) *redis.Client {
	return a.kernel.RedisClient(name)
}

// Cache returns the application's cache, for code that runs outside a
// request, such as a command. Handlers use [web.Request.Cache].
func (a *App) Cache() *cache.Cache {
	return a.kernel.Cache
}

// Features returns the application's feature flags, for code that runs
// outside a request, such as a command. Each call returns features that
// remember the values they read, so take one for a unit of work. Handlers
// use [web.Request.Features].
func (a *App) Features() *feature.Features {
	return a.kernel.Features.Fresh()
}

// Close exports the spans still waiting, within five seconds, and closes
// the application's database and Redis connections, the queue drivers that
// hold connections of their own, and the daily log file.
func (a *App) Close() error {
	errs := []error{a.shutDownTracing(), a.kernel.DB.Close(), a.kernel.Queue.Close(), a.kernel.Redis.Close()}
	for _, conn := range a.kernel.Connections {
		errs = append(errs, conn.Close())
	}
	if a.logs != nil {
		errs = append(errs, a.logs.Close())
	}

	return errors.Join(errs...)
}

// URLs returns a generator for URLs rooted at the application's URL,
// APP_URL, for code that runs outside a request, such as a command:
//
//	link, err := app.URLs().SignedRoute("unsubscribe", "user", 7)
func (a *App) URLs() *urls.Generator {
	return a.kernel.URLs()
}

// Routes returns the application's routes in the order they were
// registered, followed by its fallbacks.
func (a *App) Routes() []web.Route {
	return a.router.Routes()
}

// Events returns the application's event dispatcher, for code that runs
// outside a request, such as a command. Handlers use [web.Request.Events],
// and code in a transaction uses tx.Events().
func (a *App) Events() *event.Dispatcher {
	return a.kernel.DB.Events()
}

// Broadcast returns the application's broadcaster, for code that runs
// outside a request, such as a command. Handlers use
// [web.Request.Broadcast].
func (a *App) Broadcast() *broadcast.Broadcaster {
	return a.kernel.Broadcast
}

// Storage returns the application's default disk, from which the others
// are reached, for code that runs outside a request, such as a command.
// Handlers use [web.Request.Storage]. Local disks' URLs start at the
// application's URL, APP_URL.
func (a *App) Storage() *storage.Disk {
	return a.kernel.Storage.WithURLs(a.kernel.URLs())
}

// Mailer returns the application's mailer, for code that runs outside a
// request, such as a command. Handlers use [web.Request.Mailer].
func (a *App) Mailer() *mail.Mailer {
	return a.kernel.Mailer
}

// Hasher returns the application's password hasher, for code that runs
// outside a request, such as a command or a seeder. Handlers use
// [web.Request.Hasher].
func (a *App) Hasher() hash.Hasher {
	return hash.Hasher{Rounds: a.kernel.Config.Hashing.Rounds}
}

// Encrypter returns the application's encrypter, for code that runs
// outside a request, such as a command or a job. Handlers use
// [web.Request.Encrypter]. It fails when the application has no APP_KEY,
// or one that isn't valid for its cipher.
func (a *App) Encrypter() (*crypt.Encrypter, error) {
	return a.kernel.Encrypter()
}

// Queue returns the application's queue, for code that runs outside a
// request, such as a command or a job. Handlers use [web.Request.Queue].
func (a *App) Queue() *queue.Queue {
	return a.kernel.Queue
}

// Notifier returns the application's notifier, for code that runs outside
// a request, such as a command. Handlers use [web.Request.Notifier].
func (a *App) Notifier() *notification.Notifier {
	return a.kernel.Notifier
}

// Services returns the application's own services, which
// [Options.Services] built. The skeleton's services.From returns them as
// their own type:
//
//	func (j ChargeInvoice) Handle(ctx context.Context, app *laravel.App) error {
//		return services.From(app).Billing.Charge(ctx, j.InvoiceID)
//	}
func (a *App) Services() any {
	return a.kernel.Services
}

// BuildServices adapts the constructor of the application's own services
// to [Options.Services]. The application holds a pointer to what build
// returns:
//
//	Services: laravel.BuildServices(services.New),
func BuildServices[S any](build func(env *config.Env, app *App) S) func(env *config.Env, app *App) any {
	return func(env *config.Env, app *App) any {
		s := build(env, app)

		return &s
	}
}

// PackageServices returns the services that the application's packages
// registered with [Registrar.Services]. A package finds its own with
// [ServicesOf].
func (a *App) PackageServices() []any {
	return a.kernel.PackageServices
}

// ServicesOf returns the services of type T that a package registered with
// [Registrar.Services], from the *App or a *web.Request. A package wraps it
// in a function of its own, such as inspire.From. It panics when no
// installed package registered services of type T.
func ServicesOf[T any](from interface{ PackageServices() []any }) T {
	for _, s := range from.PackageServices() {
		if found, ok := s.(T); ok {
			return found
		}
	}
	panic(fmt.Sprintf("laravel: no package registered services of type %s: install the package in laravel.Options.Packages", reflect.TypeFor[T]()))
}

// HTTP returns the application's HTTP client, for code that runs outside a
// request, such as a command or a job. Handlers use [web.Request.HTTP].
func (a *App) HTTP() *httpclient.Client {
	return a.kernel.HTTPClient()
}

// Process returns the application's process runner, for code that runs
// outside a request, such as a command or a job. Handlers use
// [web.Request.Process].
func (a *App) Process() *process.Runner {
	return a.kernel.ProcessRunner()
}

// errNoDatabase is the error of every query in an application without
// DATABASE_URL.
var errNoDatabase = errors.New("laravel: the application has no database: set DATABASE_URL, such as postgres://postgres@127.0.0.1/laravel")

// openDatabase opens the database DATABASE_URL names.
func openDatabase(cfg *config.Config, logger *slog.Logger, drivers []db.Driver) (*db.DB, error) {
	return db.Open(db.Config{
		URL:            cfg.Database.URL,
		BasePath:       cfg.App.BasePath,
		MaxConnections: cfg.Database.MaxConnections,
		ReadHosts:      cfg.Database.ReadHosts,
		Sticky:         cfg.Database.Sticky,
		Logger:         logger,
	}, drivers...)
}

// openConnections opens the named connections in config.Database.Connections.
// Like the default database, a connection doesn't connect until its first
// query.
func openConnections(cfg *config.Config, logger *slog.Logger, drivers []db.Driver) (map[string]*db.DB, error) {
	connections := map[string]*db.DB{}
	var errs []error
	for name, connection := range cfg.Database.Connections {
		if connection.URL == "" {
			connections[name] = db.Unavailable(fmt.Errorf("laravel: the database connection %s has no URL: set it in config.Database.Connections", name))
			continue
		}

		conn, err := db.Open(db.Config{
			URL:            connection.URL,
			BasePath:       cfg.App.BasePath,
			MaxConnections: connection.MaxConnections,
			ReadHosts:      connection.ReadHosts,
			Sticky:         connection.Sticky,
			Logger:         logger,
		}, drivers...)
		if err != nil {
			errs = append(errs, fmt.Errorf("the database connection %s: %w", name, err))
			continue
		}
		connections[name] = conn
	}

	return connections, errors.Join(errs...)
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

// Migrations returns the migrations of the application that options
// describe: its own and those its packages add. Packages register to find
// them, as they do in [New]. laraveltest.RefreshDatabase uses it to build
// the test database before the application.
func Migrations(options Options) ([]db.Migration, error) {
	_, _, packages, err := prepare(options, config.Root())
	if err != nil {
		return nil, err
	}

	return slices.Concat(packages.migrations, options.Migrations), nil
}

// prepare returns the application's configuration, the environment that
// its packages and services read, and what its packages registered. The
// error lists the environment's invalid variables, which keep their
// defaults, and every package that failed to register.
func prepare(options Options, root string) (*config.Config, *config.Env, *Registrar, error) {
	env := options.Env
	if env == nil && (options.Config == nil || len(options.Packages) > 0 || options.Services != nil) {
		env = config.ReadEnv(root)
	}

	cfg := options.Config
	if cfg == nil {
		cfg = config.FromEnv(env)
	}
	own := *cfg
	if !filepath.IsAbs(own.App.BasePath) {
		own.App.BasePath = filepath.Join(root, own.App.BasePath)
	}

	packages, packagesErr := register(options.Packages, env, &own)
	var envErr error
	if env != nil {
		envErr = env.Err()
	}

	return &own, env, packages, errors.Join(envErr, packagesErr)
}

// Middleware is the middleware an application runs, apart from what its
// routes add. [Options.Middleware] receives Laravel's defaults and changes
// them:
//
//	Middleware: func(m *laravel.Middleware, cfg *config.Config) {
//		m.Web.Append(web.MiddlewareFunc(shareLocale))
//		m.Replace(middleware.ValidateCSRFToken{Except: []string{"webhooks/*"}})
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

// newMiddleware returns Laravel's default middleware as the packages, then
// the Middleware option, change it.
func newMiddleware(cfg *config.Config, conn *db.DB, redisConnections *redis.Connections, packages []func(m *Middleware), change func(m *Middleware, cfg *config.Config)) (*Middleware, error) {
	store, err := sessionStore(cfg, conn, redisConnections)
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
			middleware.ValidateCSRFToken{},
		},
	}
	if cfg.App.Cloud {
		m.Proxies = []string{"*"}
	}

	for _, change := range packages {
		change(m)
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

// storeConnection returns the database that a session or cache store keeps
// its data in: the connection that variable names, or the default database
// when it names none. A nil conn means the application has no database.
func storeConnection(conn *db.DB, connections map[string]*db.DB, variable, name string) (*db.DB, error) {
	if name == "" {
		return conn, nil
	}
	if named, ok := connections[name]; ok {
		return named, nil
	}

	return conn, fmt.Errorf("laravel: %s is set to %q, which isn't a connection in config.Database.Connections", variable, name)
}

// cacheStore returns the cache with the application's own store, or else
// the store CACHE_STORE names. A nil conn means the application has no
// database.
func cacheStore(cfg *config.Config, conn *db.DB, redisConnections *redis.Connections, own cache.Store) (*cache.Cache, error) {
	if own != nil {
		return cache.New(own, cfg.Cache.Prefix), nil
	}
	if cfg.Cache.Store != "failover" {
		store, err := namedCacheStore(cfg, conn, redisConnections, cfg.Cache.Store, "CACHE_STORE is set to")
		return cache.New(store, cfg.Cache.Prefix), err
	}

	if len(cfg.Cache.FailoverStores) == 0 {
		return nil, errors.New("laravel: CACHE_STORE is set to failover, but config.Cache.FailoverStores lists no stores")
	}
	var stores []cache.Store
	var errs []error
	for _, name := range cfg.Cache.FailoverStores {
		store, err := namedCacheStore(cfg, conn, redisConnections, name, "CACHE_FAILOVER_STORES lists")
		stores = append(stores, store)
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	return cache.New(cache.NewFailoverStore(stores...), cfg.Cache.Prefix), nil
}

// namedCacheStore returns the store called name. Setting says where the
// name came from, such as "CACHE_STORE is set to", for the error.
func namedCacheStore(cfg *config.Config, conn *db.DB, redisConnections *redis.Connections, name, setting string) (cache.Store, error) {
	switch {
	case name == "memory":
		return cache.NewMemoryStore(), nil
	case name == "database" && conn == nil:
		return nil, fmt.Errorf("laravel: %s database, but the application has no database: set DATABASE_URL", setting)
	case name == "database":
		return cache.NewDatabaseStore(conn, cfg.Cache.Table, cfg.Cache.LockTable), nil
	case name == "redis":
		values, valuesErr := redisConnections.Client(cfg.Cache.RedisConnection)
		locks, locksErr := redisConnections.Client(cfg.Cache.RedisLockConnection)
		if err := errors.Join(valuesErr, locksErr); err != nil {
			return nil, fmt.Errorf("laravel: %s redis, but REDIS_CACHE_CONNECTION or REDIS_CACHE_LOCK_CONNECTION can't be used: %w", setting, err)
		}

		return redis.NewCacheStore(values, locks), nil
	case name == "discard":
		return cache.DiscardStore{}, nil
	default:
		return nil, fmt.Errorf("laravel: %s %q, which isn't a cache store: use memory, database, redis, failover, or discard, or set Options.Cache to a store of your own", setting, name)
	}
}

// newFeatures returns the application's features, in its own store or else
// the one FEATURE_STORE names. A nil conn means the application has no
// database.
func newFeatures(cfg *config.Config, conn *db.DB, flags []feature.Definition, store feature.Store) (*feature.Features, error) {
	switch name := cfg.Features.Store; {
	case store != nil:
	case name == "memory" || name == "" && conn == nil:
		store = feature.NewMemoryStore()
	case name == "database" && conn == nil:
		return nil, errors.New("laravel: FEATURE_STORE is set to database, but the application has no database: set DATABASE_URL")
	case name == "database" || name == "":
		store = feature.NewDatabaseStore(conn, cfg.Features.Table)
	default:
		return nil, fmt.Errorf("laravel: FEATURE_STORE is set to %q, which isn't a feature store: use database or memory, or set Options.FeatureStore to a store of your own", name)
	}

	return feature.New(store, flags...)
}

// sessionStore returns the store SESSION_DRIVER names. Nil is the cookie
// driver, which keeps each session in its own cookie. A nil conn means the
// application has no database.
func sessionStore(cfg *config.Config, conn *db.DB, redisConnections *redis.Connections) (session.Store, error) {
	switch driver := cfg.Session.Driver; driver {
	case "cookie":
		return nil, nil
	case "database":
		if conn == nil {
			return nil, errors.New("laravel: SESSION_DRIVER is set to database, but the application has no database: set DATABASE_URL")
		}

		return session.NewDatabaseStore(conn, cfg.Session.Table, cfg.Session.Lifetime), nil
	case "file":
		dir := cfg.App.StoragePath("framework", "sessions")

		return session.NewFileStore(dir, cfg.Session.Lifetime), nil
	case "memory":
		return session.NewMemoryStore(cfg.Session.Lifetime), nil
	case "redis":
		client, err := redisConnections.Client(cmp.Or(cfg.Session.Connection, "default"))
		if err != nil {
			return nil, fmt.Errorf("laravel: SESSION_DRIVER is set to redis, but SESSION_CONNECTION can't be used: %w", err)
		}

		return redis.NewSessionStore(client, cfg.Cache.Prefix, cfg.Session.Lifetime), nil
	default:
		return nil, fmt.Errorf("laravel: SESSION_DRIVER is set to %q, which isn't a session driver: use cookie, file, database, redis, or memory, or replace the StartSession middleware with one that has your store", driver)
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
