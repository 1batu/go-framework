package laravel

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/db/sqlite"
	"github.com/laravel/go-framework/internal/console"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

func show(*web.Request) *web.Response {
	return web.Text("shown")
}

// application returns an application with two routes, rooted at dir.
func application(t *testing.T, dir string, change func(cfg *config.Config)) *App {
	t.Helper()

	t.Chdir(dir)
	cfg := config.Default()
	cfg.App.Env = config.Testing
	cfg.App.Key = crypt.GenerateKey(cfg.App.Cipher)
	if change != nil {
		change(cfg)
	}

	app, err := New(Options{
		Config: cfg,
		Routes: Routes{
			Web: func(route *routing.Router, _ *config.Config) {
				route.Get("/users/{user}", show).Name("users.show")
			},
			API: func(route *routing.Router, _ *config.Config) {
				route.Post("/orders", show)
			},
			Health: "/up",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	return app
}

func withoutKey(cfg *config.Config) { cfg.App.Key = "" }

// runCommand runs a command and returns what it wrote to each stream.
func runCommand(t *testing.T, app *App, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	var out, errs bytes.Buffer
	err = app.run(t.Context(), "app", args, console.New(&out, &errs))

	return out.String(), errs.String(), err
}

func TestRouteListPrintsATable(t *testing.T) {
	stdout, _, err := runCommand(t, application(t, t.TempDir(), nil), "route:list")
	if err != nil {
		t.Fatal(err)
	}

	want := "" +
		"Method    URI                 Name        Handler\n" +
		"GET|HEAD  /up                             health check\n" +
		"GET|HEAD  /users/{user}       users.show  go-framework.show\n" +
		"POST      /api/orders                     go-framework.show\n" +
		"ANY       /api/{fallback...}              go-framework.notFound\n"
	if stdout != want {
		t.Errorf("route:list printed:\n%s\nwant:\n%s", stdout, want)
	}
}

func TestRouteListFiltersAndPrintsJSON(t *testing.T) {
	app := application(t, t.TempDir(), nil)

	stdout, _, err := runCommand(t, app, "route:list", "--json", "--path=/api/")
	if err != nil {
		t.Fatal(err)
	}

	want := `[{"domain":"","methods":["POST"],"uri":"/api/orders","name":"","handler":"github.com/laravel/go-framework.show","middleware":[]},` +
		`{"domain":"","methods":[],"uri":"/api/{fallback...}","name":"","handler":"github.com/laravel/go-framework.notFound","middleware":[]}]` + "\n"
	if stdout != want {
		t.Errorf("route:list --json printed %s, want %s", stdout, want)
	}

	stdout, stderr, err := runCommand(t, app, "route:list", "--path=missing")
	if err != nil || stdout != "" || stderr != "No routes found.\n" {
		t.Errorf("an empty list printed %q and %q with error %v", stdout, stderr, err)
	}

	stdout, _, err = runCommand(t, app, "route:list", "--json", "--path=missing")
	if err != nil || stdout != "[]\n" {
		t.Errorf("an empty JSON list printed %q with error %v", stdout, err)
	}
}

func TestRouteListShowsEachRoutesMiddleware(t *testing.T) {
	app := application(t, t.TempDir(), nil)

	stdout, _, err := runCommand(t, app, "route:list", "--middleware", "--name=users")
	if err != nil {
		t.Fatal(err)
	}

	want := "" +
		"Method    URI            Name        Handler\n" +
		"GET|HEAD  /users/{user}  users.show  go-framework.show\n" +
		"                                     ⇂ middleware.EncryptCookies\n" +
		"                                     ⇂ middleware.StartSession\n" +
		"                                     ⇂ csrf.Protect\n"
	if stdout != want {
		t.Errorf("route:list --middleware printed:\n%s\nwant:\n%s", stdout, want)
	}

	stdout, _, err = runCommand(t, app, "route:list", "--json", "--name=users")
	want = `"middleware":["github.com/laravel/go-framework/middleware.EncryptCookies",` +
		`"github.com/laravel/go-framework/middleware.StartSession","github.com/laravel/go-framework/csrf.Protect"]`
	if err != nil || !strings.Contains(stdout, want) {
		t.Errorf("route:list --json printed %s with error %v, want it to contain %s", stdout, err, want)
	}
}

func TestRouteListFiltersByMethodAndName(t *testing.T) {
	app := application(t, t.TempDir(), nil)

	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"--method=post"}, "/api/orders,/api/{fallback...}"},
		{[]string{"--method=HEAD"}, "/up,/users/{user},/api/{fallback...}"},
		{[]string{"--name=users"}, "/users/{user}"},
		{[]string{"--name=users", "--method=POST"}, ""},
		{[]string{"--handler=notFound"}, "/api/{fallback...}"},
		{[]string{"-name", "users"}, "/users/{user}"},
		{[]string{"-method=post"}, "/api/orders,/api/{fallback...}"},
	} {
		stdout, _, err := runCommand(t, app, append([]string{"route:list", "--json"}, test.args...)...)
		if err != nil {
			t.Fatal(err)
		}

		var rows []struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal([]byte(stdout), &rows); err != nil {
			t.Fatal(err)
		}
		uris := make([]string, len(rows))
		for i, row := range rows {
			uris[i] = row.URI
		}
		if got := strings.Join(uris, ","); got != test.want {
			t.Errorf("route:list %v listed %q, want %q", test.args, got, test.want)
		}
	}
}

func TestKeyGenerateSetsTheKeyInDotEnv(t *testing.T) {
	tests := []struct {
		name    string
		env     string
		example string
		want    func(key string) string
	}{
		{
			name: "replacing an empty key",
			env:  "APP_NAME=Laravel\nAPP_KEY=\nAPP_ENV=local\n",
			want: func(key string) string { return "APP_NAME=Laravel\nAPP_KEY=" + key + "\nAPP_ENV=local\n" },
		},
		{
			name: "adding the line",
			env:  "APP_NAME=Laravel",
			want: func(key string) string { return "APP_NAME=Laravel\nAPP_KEY=" + key + "\n" },
		},
		{
			name:    "starting from .env.example",
			example: "APP_KEY=\nMY_APP_KEY=kept\n",
			want:    func(key string) string { return "APP_KEY=" + key + "\nMY_APP_KEY=kept\n" },
		},
		{
			name: "with no file",
			want: func(key string) string { return "APP_KEY=" + key + "\n" },
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			if test.env != "" {
				writeFile(t, filepath.Join(dir, ".env"), test.env)
			}
			if test.example != "" {
				writeFile(t, filepath.Join(dir, ".env.example"), test.example)
			}

			stdout, stderr, err := runCommand(t, application(t, dir, withoutKey), "key:generate")
			if err != nil || stdout != "" || stderr != "Application key set.\n" {
				t.Fatalf("key:generate printed %q and %q with error %v", stdout, stderr, err)
			}

			key := config.FromEnv(config.ReadEnv(dir)).App.Key
			if _, err := crypt.New(key, crypt.AES256CBC); err != nil {
				t.Errorf("the key in .env doesn't work: %v", err)
			}

			contents, _ := os.ReadFile(filepath.Join(dir, ".env"))
			if want := test.want(key); string(contents) != want {
				t.Errorf(".env is %q, want %q", contents, want)
			}
		})
	}
}

func TestKeyGenerateWritesTheDotEnvTheApplicationReads(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".env"), "APP_BASE_PATH=deploy\n")
	if err := os.Mkdir(filepath.Join(dir, "deploy"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	app, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCommand(t, app, "key:generate"); err != nil {
		t.Fatal(err)
	}

	app, err = New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if app.Config().App.Key == "" {
		t.Error("the application has no key after key:generate")
	}
}

func TestKeyGenerateKeepsAnExistingKeyUnlessForced(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".env"), "APP_KEY=base64:old\n")
	app := application(t, dir, func(cfg *config.Config) { cfg.App.Key = "base64:old" })

	if _, _, err := runCommand(t, app, "key:generate"); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("key:generate returned %v, want an error that names --force", err)
	}

	stdout, _, err := runCommand(t, app, "key:generate", "--show")
	if err != nil || !strings.HasPrefix(stdout, "base64:") {
		t.Errorf("key:generate --show printed %q with error %v", stdout, err)
	}
	if contents, _ := os.ReadFile(filepath.Join(dir, ".env")); string(contents) != "APP_KEY=base64:old\n" {
		t.Errorf(".env changed to %q", contents)
	}

	if _, _, err := runCommand(t, app, "key:generate", "--force"); err != nil {
		t.Fatal(err)
	}
	if contents, _ := os.ReadFile(filepath.Join(dir, ".env")); string(contents) == "APP_KEY=base64:old\n" {
		t.Error("key:generate --force kept the old key")
	}
}

func TestRouteListShortensHandlersUntilTheyDiffer(t *testing.T) {
	handlers := []string{"app/handlers/users.Show", "app/admin/users.Show", "app/handlers/orders.Show"}

	for handler, want := range map[string]string{
		"app/handlers/users.Show":  "handlers/users.Show",
		"app/admin/users.Show":     "admin/users.Show",
		"app/handlers/orders.Show": "orders.Show",
		"app/routes.Web.func1":     "Closure",
		"view":                     "view",
	} {
		if got := handlerLabel(handler, handlers); got != want {
			t.Errorf("%s is listed as %q, want %q", handler, got, want)
		}
	}
}

func TestCommandLineMistakesAreUsageErrors(t *testing.T) {
	app := application(t, t.TempDir(), nil)

	tests := []struct {
		args []string
		want string
	}{
		{[]string{"rouet:list"}, "unknown command `rouet:list`\n\nUsage: app [OPTIONS] <COMMAND>\n\nFor more information, try `--help`."},
		{[]string{"route:list", "users"}, "unexpected argument `users`\n\nUsage: app route:list [OPTIONS]\n\nFor more information, try `--help`."},
		{[]string{"route:list", "-bogus=users"}, "unexpected argument `-bogus`\n\nUsage: app route:list [OPTIONS]\n\nFor more information, try `--help`."},
		{[]string{"serve", "-port", "web"}, "invalid value `web` for `--port`\nexpected a whole number\n\nFor more information, try `--help`."},
		{[]string{"route:list", "--json=yes"}, "unexpected value `yes` for `--json`; no more values were expected\n\nUsage: app route:list [OPTIONS]\n\nFor more information, try `--help`."},
		{[]string{"serve", "--port=web"}, "invalid value `web` for `--port`\nexpected a whole number\n\nFor more information, try `--help`."},
		{[]string{"serve", "--port", "99999"}, "invalid value `99999` for `--port`\nexpected a number from 0 to 65535\n\nFor more information, try `--help`."},
		{[]string{"serve", "--port"}, "argument `--port` requires a value\n\nFor more information, try `--help`."},
		{[]string{"help", "rouet:list"}, "unknown command `rouet:list`\n\nUsage: app [OPTIONS] <COMMAND>\n\nFor more information, try `--help`."},
	}

	for _, test := range tests {
		_, _, err := runCommand(t, app, test.args...)
		if !errors.As(err, new(usageError)) || err.Error() != test.want {
			t.Errorf("%v returned %v, want the usage error:\n%s", test.args, err, test.want)
		}
	}
}

func TestHelpDescribesTheCommands(t *testing.T) {
	app := application(t, t.TempDir(), nil)

	for _, args := range [][]string{{}, {"--help"}, {"-help"}, {"-h"}, {"list"}} {
		if len(args) == 0 {
			args = []string{"help"}
		}
		stdout, _, err := runCommand(t, app, args...)
		if err != nil || !strings.HasPrefix(stdout, "Laravel for Go\n\nUsage: app [OPTIONS] <COMMAND>\n") ||
			!strings.Contains(stdout, "\n  serve           Serve the application\n\n cache\n  cache:clear     Clear the application cache\n\n db\n  db:seed         Seed the database with rows\n\n key\n  key:generate    Generate an application key\n\n make\n  make:migration  Create a migration\n\n migrate\n  migrate:fresh   Drop all tables and run every migration\n  migrate:status  Show whether each migration has run\n\n route\n  route:list      List registered routes\n") {
			t.Errorf("%v printed %q with error %v", args, stdout, err)
		}
	}

	want := "List registered routes\n\n" +
		"Usage: app route:list [OPTIONS]\n\n" +
		"Options:\n" +
		"      --json\n          Print the routes as JSON\n\n" +
		"      --path <TEXT>\n          Only include URIs containing this text\n\n" +
		"      --name <TEXT>\n          Only include names containing this text\n\n" +
		"      --handler <TEXT>\n          Only include handlers containing this text\n\n" +
		"      --method <METHOD>\n          Only include routes that answer this method\n\n" +
		"      --middleware\n          Show each route's middleware under its handler\n\n" +
		"  -h, --help\n          Print help\n"
	for _, args := range [][]string{{"route:list", "--help"}, {"route:list", "-help"}, {"route:list", "-h"}, {"help", "route:list"}} {
		if stdout, _, err := runCommand(t, app, args...); err != nil || stdout != want {
			t.Errorf("%v printed:\n%s\nwith error %v, want:\n%s", args, stdout, err, want)
		}
	}
}

// running starts the server on a free port and returns its URL, the
// channel that receives what serve returns once stop is called, and the
// channel that then receives what serve wrote after its first message.
func running(t *testing.T, app *App) (url string, stop func(), done <-chan error, output <-chan string) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	reader, writer := io.Pipe()
	finished := make(chan error, 1)
	go func() {
		finished <- app.run(ctx, "app", []string{"serve", "--host=127.0.0.1", "--port=0"}, console.New(io.Discard, writer))
		writer.Close()
	}()

	banner := make([]byte, 256)
	n, err := reader.Read(banner)
	if err != nil {
		t.Fatalf("the server didn't start: %v", <-finished)
	}
	rest := make(chan string, 1)
	go func() {
		written, _ := io.ReadAll(reader)
		rest <- string(written)
	}()

	_, address, _ := strings.Cut(string(banner[:n]), "`")
	url, _, _ = strings.Cut(address, "`")

	return url, cancel, finished, rest
}

func TestRunSetsTheDotEnvInTheProcessEnvironment(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".env"), "BILLING_REGION=eu\n")
	t.Setenv("BILLING_REGION", "")

	args, logger := os.Args, slog.Default()
	t.Cleanup(func() {
		os.Args = args
		slog.SetDefault(logger)
	})
	os.Args = []string{"app", "--unknown"}
	t.Chdir(dir)

	for name, cfg := range map[string]*config.Config{"read from .env": nil, "given": config.Default()} {
		os.Unsetenv("BILLING_REGION")

		app, err := New(Options{Config: cfg})
		if err != nil {
			t.Fatal(err)
		}
		if err := app.Run(t.Context()); !errors.As(err, new(usageError)) {
			t.Fatalf("Run returned %v, want a usage error", err)
		}

		if got := os.Getenv("BILLING_REGION"); got != "eu" {
			t.Errorf("with the configuration %s, BILLING_REGION is %q, want eu", name, got)
		}
	}
}

func TestServeAnswersRequestsUntilStopped(t *testing.T) {
	url, stop, done, _ := running(t, application(t, t.TempDir(), nil))

	res, err := http.Get(url + "/users/1")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "shown" {
		t.Errorf("the server answered %q, want shown", body)
	}

	stop()
	if err := <-done; err != nil {
		t.Errorf("serve returned %v after a clean stop", err)
	}

	if _, err := http.Get(url + "/users/1"); err == nil {
		t.Error("the server still accepts connections after it stopped")
	}
}

func TestServeLetsRequestsInProgressFinish(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})

	cfg := config.Default()
	cfg.App.Env = config.Testing
	t.Chdir(t.TempDir())
	app, err := New(Options{Config: cfg, Routes: Routes{API: func(route *routing.Router, _ *config.Config) {
		route.Get("/slow", func(*web.Request) *web.Response {
			close(started)
			<-release

			return web.Text("finished")
		})
	}}})
	if err != nil {
		t.Fatal(err)
	}

	url, stop, done, _ := running(t, app)

	answered := make(chan string, 1)
	go func() {
		res, err := http.Get(url + "/api/slow")
		if err != nil {
			answered <- err.Error()
			return
		}
		defer res.Body.Close()

		body, _ := io.ReadAll(res.Body)
		answered <- string(body)
	}()

	<-started
	stop()

	select {
	case err := <-done:
		t.Fatalf("serve returned %v while a request was in progress", err)
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	if got := <-answered; got != "finished" {
		t.Errorf("the request in progress got %q, want finished", got)
	}
	if err := <-done; err != nil {
		t.Errorf("serve returned %v", err)
	}
}

func TestServeCutsOffRequestsAtTheShutdownDeadline(t *testing.T) {
	started, canceled := make(chan struct{}), make(chan struct{})

	cfg := config.Default()
	cfg.App.Env = config.Testing
	cfg.Server.ShutdownTimeout = 20 * time.Millisecond
	t.Chdir(t.TempDir())
	app, err := New(Options{Config: cfg, Routes: Routes{API: func(route *routing.Router, _ *config.Config) {
		route.Get("/stuck", func(r *web.Request) *web.Response {
			close(started)
			<-r.Context().Done()
			close(canceled)

			return web.Text("late")
		})
	}}})
	if err != nil {
		t.Fatal(err)
	}

	url, stop, done, output := running(t, app)

	status := make(chan int, 1)
	go func() {
		res, err := http.Get(url + "/api/stuck")
		if err != nil {
			status <- 0
			return
		}
		res.Body.Close()

		status <- res.StatusCode
	}()

	<-started
	stop()

	if err := <-done; err != nil {
		t.Errorf("serve returned %v", err)
	}
	want := "Stopping. Waiting up to 20ms for requests in progress.\nStopped with work still in progress after 20ms.\n"
	if got := <-output; got != want {
		t.Errorf("serve wrote %q, want %q", got, want)
	}
	if got := <-status; got != http.StatusServiceUnavailable {
		t.Errorf("the request cut off got status %d, want 503", got)
	}

	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Error("the request's context wasn't canceled at the deadline")
	}
}

func writeFile(t *testing.T, path, contents string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

// commandPackage adds a command and a migration, as a package would.
type commandPackage struct{}

func (commandPackage) Register(app *Registrar) error {
	app.Commands(Command{
		Name:        "inspire:list",
		Description: "List every inspiring quote",
		Run: func(ctx context.Context, app *App, args []string) error {
			_, err := fmt.Fprintf(os.Stdout, "%s quotes for %v\n", app.Config().App.Name, args)
			return err
		},
	})
	app.Migrations(db.Migration{Name: "2026_11_10_125000_create_quotes_table", Run: createTable("quotes")})

	return nil
}

func packagedApp(t *testing.T, commands ...Command) (*App, error) {
	t.Helper()

	cfg := config.Default()
	cfg.App.Env = config.Testing
	cfg.App.Name = "Bookings"
	cfg.App.BasePath = t.TempDir()
	cfg.Database.URL = "sqlite:" + filepath.Join(cfg.App.BasePath, "database.sqlite")

	app, err := New(Options{
		Config:     cfg,
		Env:        config.NewEnv(nil),
		Drivers:    []db.Driver{sqlite.Driver},
		Packages:   []Package{commandPackage{}},
		Migrations: commandMigrations,
		Commands:   commands,
	})
	if err == nil {
		t.Cleanup(func() { _ = app.Close() })
	}

	return app, err
}

// capture runs a command and returns what it printed to standard output,
// where a command of the application's own writes.
func capture(t *testing.T, app *App, args ...string) (string, error) {
	t.Helper()

	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = write
	_, _, err = runCommand(t, app, args...)
	os.Stdout = stdout
	_ = write.Close()

	printed, _ := io.ReadAll(read)

	return string(printed), err
}

func TestAPackagesCommandRunsWithItsArguments(t *testing.T) {
	app, err := packagedApp(t)
	if err != nil {
		t.Fatal(err)
	}

	printed, err := capture(t, app, "inspire:list", "--author=Kay", "first")
	if err != nil || printed != "Bookings quotes for [--author=Kay first]\n" {
		t.Errorf("inspire:list printed %q with error %v", printed, err)
	}

	listing, _, err := runCommand(t, app, "list")
	if err != nil || !strings.Contains(listing, "\n inspire\n  inspire:list    List every inspiring quote\n") {
		t.Errorf("list printed %q with error %v", listing, err)
	}

	help, _, err := runCommand(t, app, "inspire:list", "--help")
	if err != nil || !strings.HasPrefix(help, "List every inspiring quote\n\nUsage: app inspire:list [OPTIONS] [ARGS]\n") {
		t.Errorf("inspire:list --help printed %q with error %v", help, err)
	}
}

func TestTheApplicationReplacesAPackagesCommand(t *testing.T) {
	app, err := packagedApp(t, Command{
		Name:        "inspire:list",
		Description: "List the quotes the application allows",
		Run: func(ctx context.Context, app *App, args []string) error {
			_, err := fmt.Fprintln(os.Stdout, "the application's own")
			return err
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if printed, err := capture(t, app, "inspire:list"); err != nil || printed != "the application's own\n" {
		t.Errorf("inspire:list printed %q with error %v", printed, err)
	}
}

func TestCommandsThatCantBeAddedStopTheApplication(t *testing.T) {
	run := func(context.Context, *App, []string) error { return nil }
	_, err := packagedApp(t,
		Command{Name: "migrate", Run: run},
		Command{Name: "posts:prune", Run: run},
		Command{Name: "posts:prune", Run: run},
		Command{Name: "posts:publish"},
		Command{Name: "posts publish", Run: run},
	)

	for _, want := range []string{
		"Options.Commands has a command named migrate, which is one of Laravel's",
		"Options.Commands has a command named posts:prune, which another command already has",
		"the command posts:publish from Options.Commands has no Run function",
		`Options.Commands has a command named "posts publish"`,
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("New returned %v, want an error containing %q", err, want)
		}
	}
}

func TestMigrateRunsThePackagesMigrationsInNameOrder(t *testing.T) {
	app, err := packagedApp(t)
	if err != nil {
		t.Fatal(err)
	}

	_, stderr, err := runCommand(t, app, "migrate")
	want := "Migrating `2026_11_10_120000_create_users_table`...\n" +
		"Migrating `2026_11_10_125000_create_quotes_table`...\n" +
		"Migrating `2026_11_10_130000_create_posts_table`...\n" +
		"3 migrations ran.\n"
	if err != nil || stderr != want {
		t.Errorf("migrate printed:\n%s\nwith error %v, want:\n%s", stderr, err, want)
	}
}

func TestCacheClearEmptiesTheCache(t *testing.T) {
	app := application(t, t.TempDir(), nil)
	if err := app.Cache().Put(t.Context(), "greeting", "hello", time.Hour); err != nil {
		t.Fatal(err)
	}

	_, stderr, err := runCommand(t, app, "cache:clear")
	if err != nil {
		t.Fatal(err)
	}
	if has, _ := app.Cache().Has(t.Context(), "greeting"); has {
		t.Error("cache:clear kept the cached value")
	}
	want := "The `memory` cache store only reaches this process, so other processes keep their entries.\nCache cleared.\n"
	if stderr != want {
		t.Errorf("cache:clear printed %q, want %q", stderr, want)
	}
}

func TestACommandsContextEndsWhenTheProcessIsToldToStop(t *testing.T) {
	for _, test := range []struct {
		name string
		// finish is what the command returns once its context ends.
		finish func(ctx context.Context) error
		want   error
	}{
		{"returning the context's error", func(ctx context.Context) error { return fmt.Errorf("pruning: %w", ctx.Err()) }, errInterrupted},
		{"finishing its work", func(context.Context) error { return nil }, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			started := make(chan struct{})
			app, err := packagedApp(t, Command{
				Name: "posts:prune",
				Run: func(ctx context.Context, app *App, args []string) error {
					close(started)
					<-ctx.Done()

					return test.finish(ctx)
				},
			})
			if err != nil {
				t.Fatal(err)
			}

			done := make(chan error, 1)
			go func() {
				_, _, err := runCommand(t, app, "posts:prune")
				done <- err
			}()
			<-started
			if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
				t.Fatal(err)
			}

			select {
			case err := <-done:
				if !errors.Is(err, test.want) || (test.want == nil && err != nil) {
					t.Errorf("the command returned %v, want %v", err, test.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the command's context didn't end on SIGINT")
			}
		})
	}
}
