package web

import (
	"context"
	"log/slog"
)

// LogHandler returns a handler that adds the request's ID to every record
// logged with the request's context, so one ID finds all of a request's
// log lines:
//
//	slog.InfoContext(r.Context(), "Order placed.", "order", order.ID)
func LogHandler(inner slog.Handler) slog.Handler {
	return logHandler{inner}
}

type logHandler struct {
	slog.Handler
}

func (h logHandler) Handle(ctx context.Context, record slog.Record) error {
	if id := RequestID(ctx); id != "" {
		record = record.Clone()
		record.AddAttrs(slog.String("request_id", id))
	}

	return h.Handler.Handle(ctx, record)
}

func (h logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return logHandler{h.Handler.WithAttrs(attrs)}
}

func (h logHandler) WithGroup(name string) slog.Handler {
	return logHandler{h.Handler.WithGroup(name)}
}
