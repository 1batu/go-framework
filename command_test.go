package laravel

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

func show(*web.Request) (*web.Response, error) {
	return web.Text("shown"), nil
}

// application returns an application with two routes, rooted at dir.
func application(t *testing.T, dir string, change func(cfg *config.Config)) *App {
	t.Helper()

	cfg := config.Default()
	cfg.App.Env = config.Testing
	cfg.App.Key = crypt.GenerateKey(cfg.App.Cipher)
	if change != nil {
		change(cfg)
	}

	app, err := New(Options{
		BasePath: dir,
		Config:   cfg,
		Routes: Routes{
			Web: func(route *routing.Router) {
				route.Get("/users/{user}", show).Name("users.show")
			},
			API: func(route *routing.Router) {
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

// command runs a command and returns what it wrote to each stream.
func command(t *testing.T, app *App, args ...string) (stdout, stderr string, err error) {
	t.Helper()

	var out, errs bytes.Buffer
	err = app.run(t.Context(), args, &out, &errs)

	return out.String(), errs.String(), err
}

func TestRouteListPrintsATable(t *testing.T) {
	stdout, _, err := command(t, application(t, t.TempDir(), nil), "route:list")
	if err != nil {
		t.Fatal(err)
	}

	want := "" +
		"Method    URI            Name        Handler\n" +
		"GET|HEAD  /users/{user}  users.show  github.com/laravel/go-framework.show\n" +
		"POST      /api/orders                github.com/laravel/go-framework.show\n" +
		"GET|HEAD  /up                        health check\n"
	if stdout != want {
		t.Errorf("route:list printed:\n%s\nwant:\n%s", stdout, want)
	}
}

func TestRouteListFiltersAndPrintsJSON(t *testing.T) {
	app := application(t, t.TempDir(), nil)

	stdout, _, err := command(t, app, "route:list", "--json", "--path=orders")
	if err != nil {
		t.Fatal(err)
	}

	want := `[{"domain":"","methods":["POST"],"uri":"/api/orders","name":"","handler":"github.com/laravel/go-framework.show"}]` + "\n"
	if stdout != want {
		t.Errorf("route:list --json printed %s, want %s", stdout, want)
	}

	stdout, stderr, err := command(t, app, "route:list", "--path=missing")
	if err != nil || stdout != "" || stderr != "No routes found.\n" {
		t.Errorf("an empty list printed %q and %q with error %v", stdout, stderr, err)
	}

	stdout, _, err = command(t, app, "route:list", "--json", "--path=missing")
	if err != nil || stdout != "[]\n" {
		t.Errorf("an empty JSON list printed %q with error %v", stdout, err)
	}
}

func TestRouteListFiltersByMethodAndName(t *testing.T) {
	app := application(t, t.TempDir(), nil)

	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"--method=post"}, "/api/orders"},
		{[]string{"--method=HEAD"}, "/users/{user},/up"},
		{[]string{"--name=users"}, "/users/{user}"},
		{[]string{"--name=users", "--method=POST"}, ""},
	} {
		stdout, _, err := command(t, app, append([]string{"route:list", "--json"}, test.args...)...)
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

			stdout, stderr, err := command(t, application(t, dir, withoutKey), "key:generate")
			if err != nil || stdout != "" || stderr != "Application key set.\n" {
				t.Fatalf("key:generate printed %q and %q with error %v", stdout, stderr, err)
			}

			env, err := config.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := crypt.New(env.App.Key, crypt.AES256CBC); err != nil {
				t.Errorf("the key in .env doesn't work: %v", err)
			}

			contents, _ := os.ReadFile(filepath.Join(dir, ".env"))
			if want := test.want(env.App.Key); string(contents) != want {
				t.Errorf(".env is %q, want %q", contents, want)
			}
		})
	}
}

func TestKeyGenerateKeepsAnExistingKeyUnlessForced(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".env"), "APP_KEY=base64:old\n")
	app := application(t, dir, func(cfg *config.Config) { cfg.App.Key = "base64:old" })

	if _, _, err := command(t, app, "key:generate"); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Errorf("key:generate returned %v, want an error that names --force", err)
	}

	stdout, _, err := command(t, app, "key:generate", "--show")
	if err != nil || !strings.HasPrefix(stdout, "base64:") {
		t.Errorf("key:generate --show printed %q with error %v", stdout, err)
	}
	if contents, _ := os.ReadFile(filepath.Join(dir, ".env")); string(contents) != "APP_KEY=base64:old\n" {
		t.Errorf(".env changed to %q", contents)
	}

	if _, _, err := command(t, app, "key:generate", "--force"); err != nil {
		t.Fatal(err)
	}
	if contents, _ := os.ReadFile(filepath.Join(dir, ".env")); string(contents) == "APP_KEY=base64:old\n" {
		t.Error("key:generate --force kept the old key")
	}
}

func TestCommandLineMistakesAreErrors(t *testing.T) {
	app := application(t, t.TempDir(), nil)

	tests := []struct {
		args []string
		want string
	}{
		{[]string{"rouet:list"}, "unknown command `rouet:list`"},
		{[]string{"route:list", "users"}, "unexpected argument `users`"},
		{[]string{"serve", "--port=web"}, "invalid value"},
	}

	for _, test := range tests {
		if _, _, err := command(t, app, test.args...); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%v returned %v, want an error with %q", test.args, err, test.want)
		}
	}

	stdout, _, err := command(t, app, "--help")
	if err != nil || !strings.Contains(stdout, "route:list") {
		t.Errorf("--help printed %q with error %v", stdout, err)
	}
}

// running starts the server on a free port and returns its URL and the
// channel that receives what serve returns once stop is called.
func running(t *testing.T, app *App) (url string, stop func(), done <-chan error) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	reader, writer := io.Pipe()
	finished := make(chan error, 1)
	go func() {
		finished <- app.run(ctx, []string{"serve", "--host=127.0.0.1", "--port=0"}, io.Discard, writer)
		writer.Close()
	}()

	banner := make([]byte, 256)
	n, err := reader.Read(banner)
	if err != nil {
		t.Fatalf("the server didn't start: %v", <-finished)
	}
	go io.Copy(io.Discard, reader)

	_, rest, _ := strings.Cut(string(banner[:n]), "`")
	url, _, _ = strings.Cut(rest, "`")

	return url, cancel, finished
}

func TestServeAnswersRequestsUntilStopped(t *testing.T) {
	url, stop, done := running(t, application(t, t.TempDir(), nil))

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
	app, err := New(Options{BasePath: t.TempDir(), Config: cfg, Routes: Routes{API: func(route *routing.Router) {
		route.Get("/slow", func(*web.Request) (*web.Response, error) {
			close(started)
			<-release

			return web.Text("finished"), nil
		})
	}}})
	if err != nil {
		t.Fatal(err)
	}

	url, stop, done := running(t, app)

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
	app, err := New(Options{BasePath: t.TempDir(), Config: cfg, Routes: Routes{API: func(route *routing.Router) {
		route.Get("/stuck", func(r *web.Request) (*web.Response, error) {
			close(started)
			<-r.Context().Done()
			close(canceled)

			return web.Text("late"), nil
		})
	}}})
	if err != nil {
		t.Fatal(err)
	}

	url, stop, done := running(t, app)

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

	if err := <-done; err == nil || !strings.Contains(err.Error(), "cut off") {
		t.Errorf("serve returned %v, want an error that says requests were cut off", err)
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
