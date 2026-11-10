# Request lifecycle

- [Introduction](#introduction)
- [Starting up](#starting-up)
    - [Building the application](#building-the-application)
    - [Running a command](#running-a-command)
- [Handling a request](#handling-a-request)
    - [The kernel](#the-kernel)
    - [Global middleware and routing](#global-middleware-and-routing)
    - [The route](#the-route)
    - [Sending the response](#sending-the-response)
- [Shutting down](#shutting-down)

<a name="introduction"></a>
## Introduction

You use a tool with more confidence when you know how it works. This page follows a request from the moment your program starts to the moment the response leaves, so that when something surprises you, such as middleware that runs earlier than you expected, you know where to look.

<a name="starting-up"></a>
## Starting up

<a name="building-the-application"></a>
### Building the application

Every Laravel application starts in `main.go`, which passes your options to `laravel.Run`. `Run` builds the application with `laravel.New`, which does all the work that can fail, in this order:

1. Laravel finds your application's root directory and reads the [configuration](configuration.md) from the environment and `.env`.
2. It builds the [default middleware](middleware.md#laravels-default-middleware) and passes it to your `Middleware` option, so you can change it.
3. It calls your route files, which register your routes.
4. It checks the routes and the middleware. Two routes that could answer the same request, a path that doesn't parse, a name used twice, a trusted proxy that isn't an address, and a `SESSION_DRIVER` that no session store handles are all errors.

`laravel.New` returns an error that lists every problem it found, and `laravel.Run` prints it and exits with status `1`. An invalid setting or a route conflict stops the application before it accepts a request, not when a visitor reaches the broken page.

The application that `laravel.New` returns is an `http.Handler`. Nothing in it is global, so a test can build as many applications as it likes, and each has its own routes, sessions, and configuration.

<a name="running-a-command"></a>
### Running a command

`Run` then reads the command from the command line. With no command it runs `serve`, which listens on `SERVER_HOST` and `SERVER_PORT` and answers requests until the process is told to stop. The other commands, `route:list` and `key:generate`, do their work and return.

Before it runs the command, `Run` makes the application's logger the default `slog` logger, and sets the variables from `.env` in the process's environment, so libraries that read the environment themselves see them too.

<a name="handling-a-request"></a>
## Handling a request

<a name="the-kernel"></a>
### The kernel

Go's HTTP server calls the application with a standard `*http.Request`. The application's kernel wraps it in a [`web.Request`](requests.md) and prepares it:

- It gives the request an [ID](logging.md#request-ids), or keeps the one in the `X-Request-Id` header that your load balancer set.
- It works out the visitor's address and scheme. When the request came through a [proxy you trust](middleware.md#trusting-proxies), these come from the `X-Forwarded-*` headers. Otherwise, the kernel removes those headers.
- It drops a trailing slash from the path, so `/users/` reaches the route for `/users`.
- It bounds the request's body by the [request limits](routing.md#request-limits).

A request for the [health route](routing.md#the-health-route) is answered here, before any middleware runs.

<a name="global-middleware-and-routing"></a>
### Global middleware and routing

Next, the request passes through the global middleware, which runs before Laravel knows which route matches. That order matters for two of them. `SpoofMethods` changes a form's `POST` into the `PUT` or `DELETE` it asked for, which decides the route. `HandleCORS` answers a browser's preflight request, which has no route of its own.

The router then finds the route. Routes with a [domain](routing.md#domain-routing) are tried first, then the rest. When the path has routes but none for the request's method, the response is a `405` with an `Allow` header. When no route matches, Laravel looks for a file in `public`, then for a [fallback route](routing.md#fallback-routes), and then answers with a `404`.

<a name="the-route"></a>
### The route

The route's [timeout](routing.md#timeouts) starts, and the request passes through the route's middleware: first the middleware of its group, such as the `web` group's encrypted cookies, session, and CSRF protection, then the middleware you added to the route itself.

After the middleware, Laravel reads the request's body, so a body that's malformed or too large fails before your code sees it. Then it calls your [handler](handlers.md), which returns a response.

<a name="sending-the-response"></a>
### Sending the response

A response is a plain value until it's sent, so on the way back out each middleware can change its status, headers, and cookies. An error doesn't travel back through the middleware as an error. Laravel turns it into its [error response](errors.md) as soon as the handler returns, so middleware sees every outcome as a response.

Once the outermost middleware returns, the kernel writes the response. A [stream](responses.md#streamed-responses) or a file is sent at this point, after the session has been saved. The kernel then runs the functions the handler registered with `r.OnFinish`, removes the temporary files of any uploads, and logs one line for the request.

<a name="shutting-down"></a>
## Shutting down

A deploy replaces your running application, and the visitors in the middle of a request shouldn't notice. When the process receives `SIGTERM`, or you press Ctrl+C, the server stops accepting new connections, ends its [event streams](responses.md#event-streams), and waits for the requests in progress to finish.

It waits up to 20 seconds. To change that, set `SERVER_SHUTDOWN_TIMEOUT` to a number of seconds:

```ini
SERVER_SHUTDOWN_TIMEOUT=30
```

Set it a little below the time your platform allows before it kills the process. A request still running at the deadline has its [context canceled](context.md#when-a-request-ends) and gets a `503`, and the server warns that it stopped with work still in progress. Pressing Ctrl+C a second time ends the process at once.
