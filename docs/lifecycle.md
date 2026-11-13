# Request lifecycle

- [Introduction](#introduction)
- [Starting up](#starting-up)
    - [Building the application](#building-the-application)
    - [Running a command](#running-a-command)
    - [Commands of your own](#commands-of-your-own)
- [Handling a request](#handling-a-request)
    - [The kernel](#the-kernel)
    - [Global middleware and routing](#global-middleware-and-routing)
    - [The route](#the-route)
    - [Sending the response](#sending-the-response)
- [Shutting down](#shutting-down)

<a name="introduction"></a>
## Introduction

You use a tool with more confidence when you know how it works. This page follows a request from the moment your program starts to the moment the response leaves, so that when something surprises you, such as middleware that runs earlier than you expected, you know where to look. If some of the terms are new, don't worry: each step links to the guide that covers it.

<a name="starting-up"></a>
## Starting up

<a name="building-the-application"></a>
### Building the application

Every Laravel application starts in `main.go`, which passes your options to `laravel.Run`. `Run` builds the application with `laravel.New`, which does all the work that can fail:

1. It finds your application's root directory and reads the [configuration](configuration.md) from the environment and `.env`.
2. It calls each of your [packages](packages.md), which add their routes, middleware, views, migrations, and commands.
3. It opens the [database](database.md) that `DATABASE_URL` names, with the driver your options list, and sets up the cache, sessions, queue, mail, and storage your configuration describes. Nothing connects to the database or Redis yet. The first query does, so a command such as `route:list` runs without them.
4. It builds the [default middleware](middleware.md#laravels-default-middleware), lets your packages change it, and passes it to your `Middleware` option, so you have the last word.
5. It calls your packages' route functions and your route files, which register your routes, and checks that the routes and the middleware work together.
6. It calls `services.New`, which builds your application's own [services](structure.md#the-services-directory) from your settings.

`laravel.New` returns an error that lists every problem it found, such as an invalid setting or two routes that answer the same request, and `laravel.Run` prints it and exits. So a mistake stops the application before it accepts a request, not when a visitor reaches the broken page.

The application that `laravel.New` returns is an `http.Handler`. Nothing in it is global. Laravel puts the application in the [context](context.md) of each request, job, and command it runs, so each test may build an application of its own, with its own routes, sessions, and configuration, and tests may run in parallel.

<a name="running-a-command"></a>
### Running a command

`Run` then reads the command from the command line. With no command it runs `serve`, which listens on `SERVER_HOST` and `SERVER_PORT` and answers requests until the process is told to stop. Most other [commands](console.md), such as `migrate` and `route:list`, do their work and return. A [queue worker](queues.md#running-the-worker), `queue:work`, and the [local scheduler](scheduling.md#running-the-scheduler-locally), `schedule:work`, run until they're told to stop, as `serve` does.

Before it runs the command, `Run` makes the application's logger the default `slog` logger, and sets the variables from `.env` in the process's environment, so libraries that read the environment themselves see them too.

<a name="commands-of-your-own"></a>
### Commands of your own

Not every job starts with a web request. You may need to delete stale drafts every night, or fix a few rows in production. Create a command for the job with `make:command`, which adds it to the `commands.All` list that `bootstrap/app.go` registers. Your application then runs it by name, with the same configuration and database as your routes:

```shell
go run . make:command posts:prune
go run . posts:prune
```

A command's context ends when the process is told to stop, as the server's does, so the command may finish the work in hand and return. The [console guide](console.md) covers writing, registering, and testing commands.

<a name="handling-a-request"></a>
## Handling a request

<a name="the-kernel"></a>
### The kernel

Go's HTTP server calls the application with a standard `*http.Request`. The application's kernel wraps it in a [`web.Request`](requests.md) and prepares it:

- It puts the application in the request's [context](context.md#the-application), so the code you pass `r` to reaches your configuration, database, and services.
- It gives the request an [ID](logging.md#request-ids), or keeps the one in the `X-Request-Id` header that your load balancer set.
- It works out the visitor's address and scheme, from the `X-Forwarded-*` headers when the request came through a [proxy you trust](middleware.md#trusting-proxies).
- It drops a trailing slash from the path, so `/users/` reaches the route for `/users`.
- It limits the size of the request's body, as the [request limits](routing.md#request-limits) say.

A request for the [health route](routing.md#the-health-route) is answered here, before any middleware runs.

<a name="global-middleware-and-routing"></a>
### Global middleware and routing

Next, the request passes through the global middleware, which runs before Laravel knows which route matches. That order matters for two of them. `SpoofMethods` changes a form's `POST` into the `PUT` or `DELETE` it asked for, which decides the route. `HandleCORS` answers a browser's preflight request, which has no route of its own.

The router then finds the route. When the path has routes but none for the request's method, the response is a `405`. When no route matches, Laravel looks for a file in `public`, then for a [fallback route](routing.md#fallback-routes), and then answers with a `404`.

<a name="the-route"></a>
### The route

The route's [timeout](routing.md#timeouts) starts, and the request passes through the route's middleware: first the middleware of its group, such as the `web` group's encrypted cookies, session, and CSRF protection, then the middleware you added to the route itself.

After the middleware, Laravel reads the request's body, so a body that's malformed or too large fails before your code sees it. Then it calls your [handler](handlers.md), which returns a response.

<a name="sending-the-response"></a>
### Sending the response

A response is a plain value until it's sent, so on the way back out each middleware may change its status, headers, and cookies. An error doesn't travel back through the middleware as an error. Laravel turns it into its [error response](errors.md) as soon as the handler returns, so middleware sees every outcome as a response.

Once the outermost middleware returns, the kernel writes the response. A [stream](responses.md#streamed-responses) or a file is sent at this point, after the session has been saved. The kernel then runs the functions the handler registered with [`r.OnFinish`](context.md#running-work-after-the-response), and logs one line for the request.

<a name="shutting-down"></a>
## Shutting down

A deploy replaces your running application, and the visitors in the middle of a request shouldn't notice. When the process receives `SIGTERM`, or you press Ctrl+C, the server stops accepting new connections, ends its [event streams](responses.md#event-streams), and waits for the requests in progress to finish.

It waits up to 20 seconds. To change that, set `SERVER_SHUTDOWN_TIMEOUT` to a number of seconds, a little below the time your platform allows before it kills the process:

```ini
SERVER_SHUTDOWN_TIMEOUT=30
```

The server also stops starting [ticks](scheduling.md#ticks), and waits for the ticks and [background work](context.md#background-work) in progress, within the same time. Once they're done, it runs the ticks marked `RunOnShutdown` one last time, so they can save what the requests left in memory.

A request still running at the deadline has its [context canceled](context.md#when-a-request-ends) and gets a `503`. Background work and ticks still running then have their contexts canceled too. Pressing Ctrl+C a second time ends the process at once.
