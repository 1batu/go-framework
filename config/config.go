// Package config holds an application's configuration.
//
// A [Config] has a section for each part of the framework. Its settings come
// from environment variables and the application's .env file. To read your
// own variables alongside the framework's, read the environment once with
// [ReadEnv] in the [Root] directory, and build both from it:
//
//	env := config.ReadEnv(config.Root())
//	cfg := config.FromEnv(env)
//	stripeKey := env.String("STRIPE_KEY", "")
//	if err := env.Err(); err != nil {
//		log.Fatal(err)
//	}
package config

import (
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/laravel/go-framework/crypt"
)

// Config is an application's configuration.
type Config struct {
	App      App
	Server   Server
	Session  Session
	Database Database
	Cache    Cache
	Log      Log
	Inertia  Inertia
	Features Features

	Broadcasting Broadcasting

	Filesystems Filesystems
	Mail        Mail
	Hashing     Hashing
	Social      Social
	Queue       Queue
	Redis       Redis
}

// Database holds the database connection's settings.
type Database struct {
	// URL names the database, from DATABASE_URL, such as
	// postgres://postgres@127.0.0.1/laravel. Its scheme picks the driver.
	// Empty means the application has no database.
	URL string
	// MaxConnections is the most connections the pool opens at once, from
	// DB_MAX_CONNECTIONS.
	MaxConnections int
	// Connections are the application's other databases, by name, which
	// r.Connection returns. FromEnv leaves it empty, so the application
	// fills it from the variables it chooses:
	//
	//	cfg.Database.Connections = map[string]config.Connection{
	//		"reporting": {URL: env.String("REPORTING_DATABASE_URL", "")},
	//	}
	Connections map[string]Connection
}

// Connection holds the settings of a named database connection.
type Connection struct {
	// URL names the database, as [Database.URL] does. Empty makes every
	// query on the connection fail with an error that says so.
	URL string
	// MaxConnections is the most connections the pool opens at once. Zero
	// means 10.
	MaxConnections int
}

// Cache holds the cache's settings.
type Cache struct {
	// Store is where cached values are kept, from CACHE_STORE: memory,
	// database, or discard.
	Store string
	// Connection names the database store's connection in
	// [Database.Connections], from DB_CACHE_CONNECTION. Empty means the
	// default database.
	Connection string
	// Prefix goes in front of every key, from CACHE_PREFIX, so applications
	// that share a store don't read each other's values. The default comes
	// from the application's name, such as laravel_cache_.
	Prefix string
	// Table is the database store's table, from DB_CACHE_TABLE.
	Table string
	// LockTable is the database store's table for locks, from
	// DB_CACHE_LOCK_TABLE.
	LockTable string
}

// App holds the settings that describe the application itself.
type App struct {
	// Name is the application's name, from APP_NAME.
	Name string
	// Env is where the application runs, from APP_ENV.
	Env Environment
	// Debug shows error details in responses, from APP_DEBUG. Keep it off in
	// production.
	Debug bool
	// URL is where the application is served, from APP_URL, without a
	// trailing slash.
	URL string
	// Key is the encryption key, from APP_KEY.
	Key string
	// PreviousKeys are keys the application used before, from the
	// comma-separated APP_PREVIOUS_KEYS. They decrypt, but never encrypt.
	PreviousKeys []string
	// Cipher is the encryption algorithm, from APP_CIPHER.
	Cipher crypt.Cipher
	// SignedURLIgnore names query parameters that signed URLs ignore, from
	// the comma-separated APP_SIGNED_URL_IGNORE.
	SignedURLIgnore []string
	// BasePath is the application's root directory, from APP_BASE_PATH.
	// Relative paths, such as public, resolve against it.
	BasePath string
	// Cloud says the application runs on Laravel Cloud, which sets
	// LARAVEL_CLOUD. The application then trusts Cloud's proxies.
	Cloud bool
}

// StoragePath returns the path of elem in the storage directory beneath
// the base path, where the application keeps the files it writes:
//
//	invoice := cfg.App.StoragePath("app", "invoices", "1234.pdf")
func (a App) StoragePath(elem ...string) string {
	return filepath.Join(append([]string{a.BasePath, "storage"}, elem...)...)
}

// PublicPath returns the path of elem in the public directory beneath the
// base path, which the application serves as static files:
//
//	logo := cfg.App.PublicPath("images", "logo.svg")
func (a App) PublicPath(elem ...string) string {
	return filepath.Join(append([]string{a.BasePath, "public"}, elem...)...)
}

// An Environment names where the application runs. Any name is an
// environment; these are the ones the framework knows.
type Environment string

const (
	Local      Environment = "local"
	Testing    Environment = "testing"
	Staging    Environment = "staging"
	Production Environment = "production"
)

// Server holds the HTTP server's settings.
type Server struct {
	// Host is the address to listen on, from SERVER_HOST.
	Host string
	// Port is the port to listen on, from SERVER_PORT.
	Port int
	// ShutdownTimeout is how long requests in flight get to finish once the
	// server is told to stop, from SERVER_SHUTDOWN_TIMEOUT in seconds.
	ShutdownTimeout time.Duration
	// MaxFileUploads is how many files one request may upload, from
	// SERVER_MAX_FILE_UPLOADS.
	MaxFileUploads int
	// MaxInputVars is how many fields one request may send, from
	// SERVER_MAX_INPUT_VARS.
	MaxInputVars int
}

// Session holds the session's settings. Cookies the application sets copy
// Path, Domain, Secure, and SameSite.
type Session struct {
	// Driver is where session data is kept, from SESSION_DRIVER: cookie,
	// file, database, or memory.
	Driver string
	// Connection names the database driver's connection in
	// [Database.Connections], from SESSION_CONNECTION. Empty means the
	// default database.
	Connection string
	// Table is the database driver's table, from SESSION_TABLE.
	Table string
	// Lifetime is how long an idle session lasts, from SESSION_LIFETIME in
	// minutes.
	Lifetime time.Duration
	// ExpireOnClose ends the session when the browser closes, from
	// SESSION_EXPIRE_ON_CLOSE.
	ExpireOnClose bool
	// Encrypt encrypts session data before it is stored, from
	// SESSION_ENCRYPT. The cookie driver always encrypts.
	Encrypt bool
	// Cookie is the session cookie's name, from SESSION_COOKIE. The default
	// comes from the application's name, such as laravel_session.
	Cookie string
	// Path is the cookie's path, from SESSION_PATH.
	Path string
	// Domain is the cookie's domain, from SESSION_DOMAIN.
	Domain string
	// Secure says when the cookie is sent only over HTTPS, from
	// SESSION_SECURE_COOKIE.
	Secure Secure
	// HTTPOnly hides the cookie from JavaScript, from SESSION_HTTP_ONLY.
	HTTPOnly bool
	// SameSite is the cookie's SameSite attribute, from SESSION_SAME_SITE:
	// lax, strict, or none.
	SameSite http.SameSite
}

// Secure says when a cookie is sent only over HTTPS. The zero value,
// [SecureAuto], follows the request.
type Secure int

const (
	SecureAuto   Secure = iota // when the request arrived over HTTPS
	SecureAlways               // always
	SecureNever                // never
)

// Log holds the logger's settings.
type Log struct {
	// Level is the lowest level that is logged, from LOG_LEVEL: debug,
	// info, warning, or error. It also accepts warn for warning, notice for
	// info, and critical, alert, and emergency for error.
	Level slog.Level
	// Format is text or json, from LOG_FORMAT.
	Format string
}

// Inertia holds the settings of Inertia's server-side rendering.
type Inertia struct {
	// SSR renders Inertia pages on the server first, from INERTIA_SSR.
	SSR bool
	// SSRURL is where the server-side rendering server listens, from
	// INERTIA_SSR_URL.
	SSRURL string
}

// Default returns the configuration of an application with no environment
// variables set.
func Default() *Config {
	return FromEnv(NewEnv(nil))
}

// FromEnv returns the configuration that env describes. Check [Env.Err]
// afterward for the settings that are invalid.
func FromEnv(env *Env) *Config {
	name := env.String("APP_NAME", "Laravel")
	cloud := env.Bool("LARAVEL_CLOUD", false)

	return &Config{
		App: App{
			Name:            name,
			Env:             Environment(env.String("APP_ENV", string(Production))),
			Debug:           env.Bool("APP_DEBUG", false),
			URL:             strings.TrimRight(env.String("APP_URL", "http://localhost"), "/"),
			Key:             env.String("APP_KEY", ""),
			PreviousKeys:    env.List("APP_PREVIOUS_KEYS"),
			Cipher:          Value(env, "APP_CIPHER", crypt.AES256CBC, parseCipher),
			SignedURLIgnore: env.List("APP_SIGNED_URL_IGNORE"),
			BasePath:        env.String("APP_BASE_PATH", "."),
			Cloud:           cloud,
		},
		Server: serverFromEnv(env, cloud),
		Session: Session{
			Driver:        strings.ToLower(env.String("SESSION_DRIVER", "cookie")),
			Connection:    env.String("SESSION_CONNECTION", ""),
			Table:         env.String("SESSION_TABLE", "sessions"),
			Lifetime:      time.Duration(Value(env, "SESSION_LIFETIME", 120, parseCount)) * time.Minute,
			ExpireOnClose: env.Bool("SESSION_EXPIRE_ON_CLOSE", false),
			Encrypt:       env.Bool("SESSION_ENCRYPT", false),
			Cookie:        env.String("SESSION_COOKIE", slug(name)+"_session"),
			Path:          env.String("SESSION_PATH", "/"),
			Domain:        env.String("SESSION_DOMAIN", ""),
			Secure:        Value(env, "SESSION_SECURE_COOKIE", SecureAuto, parseSecure),
			HTTPOnly:      env.Bool("SESSION_HTTP_ONLY", true),
			SameSite:      Value(env, "SESSION_SAME_SITE", http.SameSiteLaxMode, parseSameSite),
		},
		Database: Database{
			URL:            env.String("DATABASE_URL", ""),
			MaxConnections: Value(env, "DB_MAX_CONNECTIONS", 10, parseCount),
		},
		Cache: Cache{
			Store:      strings.ToLower(env.String("CACHE_STORE", "memory")),
			Connection: env.String("DB_CACHE_CONNECTION", ""),
			Prefix:     env.String("CACHE_PREFIX", slug(name)+"_cache_"),
			Table:      env.String("DB_CACHE_TABLE", "cache"),
			LockTable:  env.String("DB_CACHE_LOCK_TABLE", "cache_locks"),
		},
		Log: Log{
			Level:  Value(env, "LOG_LEVEL", slog.LevelInfo, parseLevel),
			Format: Value(env, "LOG_FORMAT", "text", parseLogFormat),
		},
		Inertia: Inertia{
			SSR:    env.Bool("INERTIA_SSR", false),
			SSRURL: strings.TrimRight(env.String("INERTIA_SSR_URL", "http://127.0.0.1:13714"), "/"),
		},
		Features: featuresFromEnv(env),

		Broadcasting: broadcastingFromEnv(env),

		Filesystems: filesystemsFromEnv(env),
		Mail:        mailFromEnv(env, name),
		Hashing:     hashingFromEnv(env),
		Social:      socialFromEnv(env),
		Queue:       queueFromEnv(env),
		Redis:       redisFromEnv(env),
	}
}

// serverFromEnv listens where Laravel Cloud expects, on every interface and
// Cloud's PORT, unless SERVER_HOST or SERVER_PORT say otherwise.
func serverFromEnv(env *Env, cloud bool) Server {
	host, port := "127.0.0.1", 8000
	if cloud {
		host = "::"
		// PORT is Cloud's to set, not the application's, so an invalid one
		// keeps the default instead of stopping the application.
		if cloud, err := parsePort(env.String("PORT", "")); err == nil {
			port = cloud
		}
	}

	return Server{
		Host:            env.String("SERVER_HOST", host),
		Port:            Value(env, "SERVER_PORT", port, parsePort),
		ShutdownTimeout: time.Duration(Value(env, "SERVER_SHUTDOWN_TIMEOUT", 20, parseCount)) * time.Second,
		MaxFileUploads:  Value(env, "SERVER_MAX_FILE_UPLOADS", 20, parseCount),
		MaxInputVars:    Value(env, "SERVER_MAX_INPUT_VARS", 1000, parseCount),
	}
}

func parseCipher(value string) (crypt.Cipher, error) {
	cipher, err := crypt.ParseCipher(value)
	if err != nil {
		return 0, errors.New("isn't a supported cipher: aes-128-cbc, aes-256-cbc, aes-128-gcm, or aes-256-gcm")
	}

	return cipher, nil
}

func parsePort(value string) (int, error) {
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil || port == 0 {
		return 0, errors.New("isn't a port from 1 to 65535")
	}

	return int(port), nil
}

func parseCount(value string) (int, error) {
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return 0, errors.New("isn't a whole number of zero or more")
	}

	return n, nil
}

func parseSecure(value string) (Secure, error) {
	secure, err := parseBool(value)
	if err != nil {
		return SecureAuto, err
	}
	if secure {
		return SecureAlways, nil
	}

	return SecureNever, nil
}

func parseSameSite(value string) (http.SameSite, error) {
	switch strings.ToLower(value) {
	case "lax":
		return http.SameSiteLaxMode, nil
	case "strict":
		return http.SameSiteStrictMode, nil
	case "none":
		return http.SameSiteNoneMode, nil
	}

	return 0, errors.New("isn't lax, strict, or none")
}

// parseLevel accepts slog's level names and Laravel's, which have more levels
// than slog does.
func parseLevel(value string) (slog.Level, error) {
	switch strings.ToLower(value) {
	case "debug":
		return slog.LevelDebug, nil
	case "info", "notice":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error", "critical", "alert", "emergency":
		return slog.LevelError, nil
	}

	return 0, errors.New("isn't a log level: debug, info, warning, or error")
}

func parseLogFormat(value string) (string, error) {
	switch format := strings.ToLower(value); format {
	case "text", "json":
		return format, nil
	}

	return "", errors.New("isn't text or json")
}

// slug returns name's ASCII letters and digits in lower case, with each run of
// other characters as one underscore: "My App" is "my_app".
func slug(name string) string {
	ascii := strings.Map(func(r rune) rune {
		if r > unicode.MaxASCII {
			return -1
		}

		return unicode.ToLower(r)
	}, name)

	words := strings.FieldsFunc(ascii, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})

	return strings.Join(words, "_")
}
