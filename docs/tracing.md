# Tracing

- [Introduction](#introduction)
- [Exporting traces](#exporting-traces)
    - [Sentry](#sentry)
    - [Sampling](#sampling)
- [What's traced](#whats-traced)
- [Your own spans](#your-own-spans)
    - [Spans in long-running commands](#spans-in-long-running-commands)
- [Traces across services](#traces-across-services)
- [Exporting another way](#exporting-another-way)

<a name="introduction"></a>
## Introduction

When a page is slow, a trace shows you where the time went. A trace is a timeline of one request. Each query, cache read, and outgoing request is a timed span inside the request's span, so you can see which one took the longest. Laravel exports traces with [OpenTelemetry](https://opentelemetry.io) to any tool that accepts OTLP, such as Sentry, Honeycomb, Grafana Tempo, or Jaeger.

You don't add any code to get these spans. Requests, console commands, queued jobs, queries, and the rest of the work in [What's traced](#whats-traced) are already spans, so you may turn on the exporter and start reading traces.

<a name="exporting-traces"></a>
## Exporting traces

To export traces, set OpenTelemetry's standard environment variables in your `.env`. Laravel starts exporting once you set an endpoint:

```ini
OTEL_SERVICE_NAME=storefront
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318
```

To try tracing on your own machine, you may run [Jaeger](https://www.jaegertracing.io) in Docker. It accepts traces at the endpoint above, and shows them at `http://localhost:16686`:

```shell
docker run --rm -p 4318:4318 -p 16686:16686 jaegertracing/jaeger
```

These are the variables most applications set:

| Variable | What it does |
| --- | --- |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | The base URL to send traces to. Laravel adds `/v1/traces`. |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | The full URL to send traces to, instead of the base URL. |
| `OTEL_EXPORTER_OTLP_HEADERS`, `OTEL_EXPORTER_OTLP_TRACES_HEADERS` | Headers to send, such as an API key: `x-api-key=secret`. |
| `OTEL_SERVICE_NAME` | The name your tracing tool groups your traces under. Your `APP_NAME` by default. |
| `OTEL_RESOURCE_ATTRIBUTES` | More attributes for your service, such as `deployment.environment.name=production`. |
| `OTEL_SDK_DISABLED` | Set to `true` to stop exporting without removing the endpoint. |

Laravel exports spans in batches in the background, so a request never waits for your tracing tool. If the tool is unreachable, your application keeps running and logs a warning. Before a console command exits or the server stops, Laravel exports the spans that are still waiting. An application without an endpoint starts no spans at all, so tracing costs it nothing until you turn it on.

<a name="sentry"></a>
### Sentry

[Sentry](https://sentry.io) accepts traces over OTLP. You'll find your project's OTLP traces endpoint and public key under **Client Keys (DSN)** in the project's settings. Set them in your `.env`:

```ini
OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=https://o123456.ingest.us.sentry.io/api/7891011/integration/otlp/v1/traces
OTEL_EXPORTER_OTLP_TRACES_HEADERS="x-sentry-auth=sentry sentry_key=your-public-key"
```

To send errors to Sentry too, give your application a logger with the `slog` handler from Sentry's Go SDK, as [Sending logs elsewhere](logging.md#sending-logs-elsewhere) shows.

<a name="sampling"></a>
### Sampling

By default, Laravel exports every trace. A busy application can produce more traces than you want to pay to store, so you may keep a share of them with a sampler:

```ini
OTEL_TRACES_SAMPLER=parentbased_traceidratio
OTEL_TRACES_SAMPLER_ARG=0.1
```

With these settings, Laravel keeps one in ten of the traces that start in your service. A request that continues another service's trace follows that service's decision instead, so a trace is either kept whole or dropped whole.

<a name="whats-traced"></a>
## What's traced

Laravel names each span the way tracing tools expect, and gives it the attributes from OpenTelemetry's semantic conventions:

| Span | Name |
| --- | --- |
| Each request | The method and route, such as `GET /users/{user}` |
| Each [console command](console.md), except [long-running commands](console.md#long-running-commands) | The command's name, such as `reports:generate` |
| Each attempt of a [queued job](queues.md) | The job's name |
| Each [outgoing request](http-client.md) | The method, such as `GET` |
| Each [database](database.md) query | The statement, such as `SELECT` |
| Each [cache](cache.md) operation | The operation, such as `cache.get` |

Laravel marks a span as failed when its request responds with a `5xx` status, its command or job attempt fails, its query fails, or its outgoing request gets a `4xx` or `5xx` response or none. Spans never include the values bound to a query or the values you cache.

Spans follow the context. A query, cache operation, or outgoing request becomes a span when the context you pass it belongs to a request, command, job, or [span of your own](#your-own-spans). Pass `r`, or the `ctx` your command or job receives, down to the code that does the work. A new `context.Background()` carries neither the span nor the application, so pass along the context you received rather than starting a new one.

<a name="your-own-spans"></a>
## Your own spans

The framework's spans tell you which query was slow, but not which part of your own code ran it. To see that, start a span of your own with `tracing.Start`. Your span becomes a child of the current request's or command's span, and the queries and outgoing requests you run with the context it returns become its children.

This function, from an application's weekly email, finds a user's most popular posts:

```go
package digest

import (
	"context"

	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/tracing"
	"go.opentelemetry.io/otel/attribute"

	"app/models"
)

func PopularPosts(ctx context.Context, user models.User) ([]models.Post, error) {
	ctx, span := tracing.Start(ctx, "PopularPosts", attribute.Int64("user.id", user.ID))
	defer span.End()

	return model.Query[models.Post]().
		Where("user_id", "=", user.ID).
		Where("votes", ">", 100).
		OrderByDesc("votes").
		Limit(5).
		Get(ctx)
}
```

A span records only the attributes you give it. This span records the user's ID, so their email address stays out of your traces. The span is OpenTelemetry's own `trace.Span`, so you may add attributes as you go with `span.SetAttributes`, or mark the span as failed with `span.SetStatus(codes.Error, err.Error())`.

Messages you [log](logging.md) with a span's context, at or above your log level, become the span's events. [Background work](context.md#background-work) that you start with `r.Background` or `laravel.Background` stays in the span that started it.

<a name="spans-in-long-running-commands"></a>
### Spans in long-running commands

A [long-running command](console.md#long-running-commands) has no span, so its queries aren't traced. In one, `tracing.Start` begins a new trace instead. Start a span for each pass through the work, so each pass is a trace of its own. This `WatchFeeds` command refreshes your feeds every five minutes:

```go
package commands

import (
	"context"
	"time"

	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/tracing"
)

func (*WatchFeeds) LongRunning() bool { return true }

func (*WatchFeeds) Run(ctx context.Context, c *console.Console) error {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for {
		if err := refresh(ctx); err != nil {
			return err
		}

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func refresh(ctx context.Context) error {
	ctx, span := tracing.Start(ctx, "feeds:refresh")
	defer span.End()

	return refreshFeeds(ctx)
}
```

Here, `refreshFeeds` is your application's own code, which fetches each feed and stores its new posts.

<a name="traces-across-services"></a>
## Traces across services

When one of your services calls another, you'll want a single trace that follows the request through both. Laravel uses W3C Trace Context headers for this. A request that arrives with a `traceparent` header continues the trace the header names, and each [outgoing request](http-client.md) sends the header, so the services you call can continue your trace.

A [queued job](queues.md) continues the trace of the request or command that dispatched it, even when a worker on another server runs the job. Each job in a [chain](queues.md#job-chains) continues the trace of the job before it.

<a name="exporting-another-way"></a>
## Exporting another way

The `OTEL_*` variables configure an exporter that sends traces over HTTP. To export spans another way, such as with an exporter from your tracing vendor's Go module, build your own OpenTelemetry tracer provider. First, add OpenTelemetry's SDK and the exporter to your module:

```shell
go get go.opentelemetry.io/otel/sdk go.opentelemetry.io/otel/exporters/stdout/stdouttrace
```

Then set your provider as the `TracerProvider` option in `main.go`. This provider prints each span to your terminal, which helps while you debug a span's attributes:

```go
package main

import (
	"log"

	laravel "github.com/laravel/go-framework"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"app/bootstrap"
)

func main() {
	options := bootstrap.Options()

	exporter, err := stdouttrace.New(stdouttrace.WithPrettyPrint())
	if err != nil {
		log.Fatal(err)
	}
	options.TracerProvider = sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter))

	laravel.Run(options)
}
```

Laravel then uses your provider instead of the exporter that the `OTEL_*` variables configure, and shuts it down when your application exits. Setting it in `main.go` rather than `bootstrap/app.go` keeps your tests from printing spans.

`main` builds your provider before Laravel reads `.env`, so OpenTelemetry's SDK reads variables such as `OTEL_SERVICE_NAME` and `OTEL_TRACES_SAMPLER` for it only from the process's environment. To name your service in code instead, pass the provider a resource with `sdktrace.WithResource`.
