package laravel

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/internal/terminal"
	"github.com/laravel/go-framework/web"
)

// newLogger returns the logger of an application without one of its own. It
// writes to standard error as LOG_FORMAT says, with short request lines in
// the local environment.
func newLogger(cfg *config.Config) *slog.Logger {
	options := &slog.HandlerOptions{Level: cfg.Log.Level}

	var handler slog.Handler = slog.NewTextHandler(os.Stderr, options)
	switch {
	case cfg.Log.Format == "json":
		handler = slog.NewJSONHandler(os.Stderr, options)
	case cfg.App.Env == config.Local:
		handler = requestLines{handler, os.Stderr, terminal.Detect(os.Stderr)}
	}

	return slog.New(web.LogHandler(handler))
}

// requestLines writes the request log as short lines, such as
// GET /users/7  200  1.5ms, and passes every other record to the handler
// it wraps.
type requestLines struct {
	slog.Handler
	w      io.Writer
	colors terminal.Colors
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

	tone := map[int64]terminal.Tone{2: terminal.Success, 3: terminal.Info, 4: terminal.Warning, 5: terminal.Error}[status/100]
	elapsed := terminal.Elapsed(time.Duration(duration * float64(time.Millisecond)))
	line := fmt.Sprintf("%s %s  %s  %s\n",
		terminal.Accent.Paint(fmt.Sprintf("%-7s", method), h.colors),
		path,
		tone.Paint(strconv.FormatInt(status, 10), h.colors),
		terminal.Muted.Paint(elapsed, h.colors),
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
