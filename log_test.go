package laravel

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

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

func TestDailyChannelWritesTodaysFileAtItsOwnLevelAndKeepsTheNewestDays(t *testing.T) {
	t.Chdir(t.TempDir())
	base := t.TempDir()
	logs := filepath.Join(base, "storage", "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"laravel-2026-01-01.log", "laravel-2026-01-02.log", "laravel-2026-01-03.log", "laravel-notes.log"} {
		if err := os.WriteFile(filepath.Join(logs, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cfg := config.Default()
	cfg.App.BasePath = base
	cfg.Log.Channels = []config.LogChannel{{Name: "daily", Level: slog.LevelWarn, Format: "json"}}
	cfg.Log.Days = 2
	app, err := New(Options{
		Config: cfg,
		Routes: Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Get("/users/{user}", show)
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://localhost/api/users/7", nil))
	app.kernel.Logger.Warn("the cache is cold", "store", "memory")
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}

	today := "laravel-" + time.Now().Format(time.DateOnly) + ".log"
	entries, err := os.ReadDir(logs)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{"laravel-2026-01-03.log", today, "laravel-notes.log"}; !slices.Equal(names, want) {
		t.Errorf("storage/logs holds %q, want %q", names, want)
	}

	written, err := os.ReadFile(filepath.Join(logs, today))
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(written)), "\n"); len(lines) != 1 || !strings.Contains(lines[0], `"level":"WARN","msg":"the cache is cold","store":"memory"`) {
		t.Errorf("today's file holds %q, want only the warning, as JSON", written)
	}
}

func TestInvalidLogChannelsAreAllReported(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg := config.Default()
	cfg.App.BasePath = t.TempDir()
	cfg.Log.Channels = []config.LogChannel{{Name: "slack"}, {Name: "stdout", Format: "xml"}, {Name: "stderr"}, {Name: "stderr"}}

	_, err := New(Options{Config: cfg})
	if err == nil {
		t.Fatal("New succeeded, want the invalid channels reported")
	}
	for _, want := range []string{
		`log: "slack" isn't a log channel: stderr, stdout, or daily`,
		`log: the stdout channel's format is "xml", which isn't text or json`,
		`log: the stderr channel is listed twice`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("New() = %v\nwant it to contain %q", err, want)
		}
	}
}

func TestPackageLogLevelsFilterByCallerPackage(t *testing.T) {
	var buf bytes.Buffer
	base := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	handler := packageLevels{
		Handler: base,
		base:    slog.LevelWarn,
		overrides: map[string]slog.Level{
			"go-framework": slog.LevelDebug,
		},
	}
	logger := slog.New(handler)
	logger.Debug("visible from go-framework")

	if !strings.Contains(buf.String(), "visible from go-framework") {
		t.Errorf("log output = %q, want debug line from matched package", buf.String())
	}

	buf.Reset()
	strict := slog.New(packageLevels{
		Handler:   base,
		base:      slog.LevelWarn,
		overrides: map[string]slog.Level{"sms": slog.LevelDebug},
	})
	strict.Info("suppressed info")
	strict.Warn("visible warn")
	if strings.Contains(buf.String(), "suppressed info") || !strings.Contains(buf.String(), "visible warn") {
		t.Errorf("log output = %q, want warn only", buf.String())
	}
}
