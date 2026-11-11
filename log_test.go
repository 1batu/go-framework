package laravel

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/internal/terminal"
	"github.com/laravel/go-framework/routing"
)

func TestLocalRequestLogLinesAreShort(t *testing.T) {
	var logged bytes.Buffer
	logger := slog.New(requestLines{slog.NewTextHandler(&logged, nil), &logged, terminal.Plain})
	t.Chdir(t.TempDir())
	app, err := New(Options{
		Config: config.Default(),
		Logger: logger,
		Routes: Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Get("/users/{user}", show)
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://localhost/api/users/7", nil))
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://localhost/api/users/Taylor%20Otwell", nil))
	logger.Warn("the cache is cold", "store", "memory")

	lines := strings.Split(logged.String(), "\n")
	if !regexp.MustCompile(`^GET     /api/users/7  200  \d+\.\dms$`).MatchString(lines[0]) {
		t.Errorf("the request was logged as %q", lines[0])
	}
	if !regexp.MustCompile(`^GET     /api/users/Taylor Otwell  200  \d+\.\dms$`).MatchString(lines[1]) {
		t.Errorf("the request for a path with a space was logged as %q", lines[1])
	}
	if !strings.Contains(lines[2], `level=WARN msg="the cache is cold" store=memory`) {
		t.Errorf("the warning was logged as %q", lines[2])
	}
}
