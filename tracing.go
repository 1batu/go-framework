package laravel

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/internal/telemetry"
)

// tracerScope is the instrumentation scope of the framework's spans.
const tracerScope = "github.com/laravel/go-framework"

// startTracing gives the application its tracer: own's, or else the OTLP
// exporter's that config.Tracing describes. Without either, the
// application starts no spans.
func (a *App) startTracing(cfg *config.Config, logger *slog.Logger, own trace.TracerProvider) error {
	provider := own
	if provider == nil && cfg.Tracing.Endpoint != "" {
		exporter, err := otlptracehttp.New(context.Background(),
			otlptracehttp.WithEndpointURL(cfg.Tracing.Endpoint),
			otlptracehttp.WithHeaders(cfg.Tracing.Headers),
		)
		if err != nil {
			return err
		}
		provider = sdktrace.NewTracerProvider(
			sdktrace.WithBatcher(loggedExporter{exporter, logger}),
			sdktrace.WithResource(serviceResource(cfg)),
			sdktrace.WithSampler(sampler(cfg.Tracing)),
		)
	}
	if provider == nil {
		return nil
	}

	a.tracer = provider.Tracer(tracerScope)
	a.kernel.Tracer = a.tracer
	if shutdown, ok := provider.(interface{ Shutdown(context.Context) error }); ok {
		a.stopTracing = shutdown.Shutdown
	}

	return nil
}

// startCommandSpan gives the command's context the application's tracer,
// and starts the command's span, unless the command is long-running. It
// returns a nil span without a tracer or for a long-running command.
func (a *App) startCommandSpan(ctx context.Context, command Command) (context.Context, trace.Span) {
	if a.tracer == nil {
		return ctx, nil
	}
	ctx = telemetry.WithTracer(ctx, a.tracer)
	if long, ok := command.(interface{ LongRunning() bool }); ok && long.LongRunning() {
		return ctx, nil
	}

	return a.tracer.Start(ctx, command.Name())
}

// endCommandSpan ends the command's span with its exit code. A nonzero code
// marks it as failed.
func endCommandSpan(span trace.Span, err error) {
	if span == nil {
		return
	}
	code := 0
	if exit, ok := errors.AsType[*console.ExitError](err); ok {
		code = exit.Code
	} else if err != nil {
		code = 1
	}
	span.SetAttributes(attribute.Int("process.exit.code", code))
	if code != 0 {
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}

// shutDownTracing exports the spans that are still waiting, within five
// seconds.
func (a *App) shutDownTracing() error {
	if a.stopTracing == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	return a.stopTracing(ctx)
}

func serviceResource(cfg *config.Config) *resource.Resource {
	var attrs []attribute.KeyValue
	for key, value := range cfg.Tracing.ResourceAttributes {
		attrs = append(attrs, attribute.String(key, value))
	}
	name := cmp.Or(cfg.Tracing.ServiceName, cfg.Tracing.ResourceAttributes["service.name"], cfg.App.Name)

	return resource.NewSchemaless(append(attrs, attribute.String("service.name", name))...)
}

func sampler(cfg config.Tracing) sdktrace.Sampler {
	ratio := sdktrace.TraceIDRatioBased(cfg.SamplerRatio)
	switch cfg.Sampler {
	case "always_on":
		return sdktrace.AlwaysSample()
	case "always_off":
		return sdktrace.NeverSample()
	case "traceidratio":
		return ratio
	case "parentbased_always_off":
		return sdktrace.ParentBased(sdktrace.NeverSample())
	case "parentbased_traceidratio":
		return sdktrace.ParentBased(ratio)
	}

	return sdktrace.ParentBased(sdktrace.AlwaysSample())
}

// loggedExporter logs a failed export with the application's logger, in
// place of OpenTelemetry's global error handler, and drops the spans.
type loggedExporter struct {
	sdktrace.SpanExporter
	logger *slog.Logger
}

func (e loggedExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	if err := e.SpanExporter.ExportSpans(ctx, spans); err != nil {
		e.logger.WarnContext(ctx, "tracing: spans couldn't be exported", "error", err, "spans", len(spans))
	}

	return nil
}
