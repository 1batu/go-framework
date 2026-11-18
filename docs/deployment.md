# Deployment

- [Introduction](#introduction)
- [Building for production](#building-for-production)
- [What goes on the server](#what-goes-on-the-server)
- [Environment configuration](#environment-configuration)
- [Running the server](#running-the-server)
    - [Behind a load balancer](#behind-a-load-balancer)
    - [Health checks](#health-checks)
- [Running migrations](#running-migrations)
- [Queue workers and the scheduler](#queue-workers-and-the-scheduler)
- [Deploying to Laravel Cloud](#deploying-to-laravel-cloud)

<a name="introduction"></a>
## Introduction

When you're ready to put your application in front of real users, you'll build it for production, give it a production environment, and keep its server, queue workers, and scheduler running. This guide walks through each step. If you'd rather not manage servers at all, skip ahead to [Laravel Cloud](#deploying-to-laravel-cloud), the fastest way to ship and scale a Laravel Go application.

<a name="building-for-production"></a>
## Building for production

Your application compiles to a single binary, with your migrations, seeders, and [views](views.md) built in. Build your frontend's assets, then the binary:

```shell
npm run build
go build -o app .
```

`go build` writes the binary to `app` in your application's directory. To build for a server with another operating system or processor, set `GOOS` and `GOARCH`, as in `GOOS=linux GOARCH=amd64 go build -o app .`.

If you use Inertia's [server-side rendering](inertia.md#server-side-rendering), build with `npm run build:ssr` instead, and set `INERTIA_SSR=true` in your production environment.

<a name="what-goes-on-the-server"></a>
## What goes on the server

The binary holds your Go code and your views, but your application still reads a few directories while it runs. Put these next to the binary on your server:

- `public/`, which holds the assets that `npm run build` writes to `public/build/`
- `storage/`, which your application writes to, such as for uploads and log files
- `bootstrap/ssr/`, if you use server-side rendering

Start the binary from your application's directory, the one that contains `public/` and `storage/`. If your process manager starts it from somewhere else, set [`APP_BASE_PATH`](configuration.md#the-base-path) to your application's directory.

> [!NOTE]
> A local `storage/` directory belongs to one server, and many hosts erase it on every deploy. In production, keep uploads on an [S3-compatible disk](filesystem.md#s3-compatible-disks) instead.

<a name="environment-configuration"></a>
## Environment configuration

Your production environment needs its own settings, either in a `.env` file next to the binary or in your host's environment variables. At a minimum, set these:

```ini
APP_ENV=production
APP_DEBUG=false
APP_KEY=base64:...
APP_URL=https://example.com
DATABASE_URL=postgres://app:secret@db.internal/example
```

Use a different key in production than on your machine. On [Laravel Cloud](#deploying-to-laravel-cloud), each environment gets its own key automatically. On your own servers, generate one with `./app key:generate --show`. As your application grows, the [configuration guide](configuration.md) shows you how to add settings of your own and read them anywhere in your code.

> [!WARNING]
> Always set `APP_DEBUG` to `false` in production. With debug mode on, a server error's page shows the error's message, and a panic's stack, to anyone who visits it.

<a name="running-the-server"></a>
## Running the server

Run the binary with no arguments to serve your application:

```shell
./app
```

The server listens on `127.0.0.1:8000` by default, which only your own machine can reach. In a container, or anywhere the server must accept connections from other machines, listen on every interface instead:

```ini
SERVER_HOST=0.0.0.0
SERVER_PORT=8000
```

Run the server under a process manager, such as systemd or your container platform, so it starts with the machine and restarts if it stops. To deploy a new version, replace the binary and restart the process. The server [stops gracefully](lifecycle.md#shutting-down): on `SIGTERM`, it gives the requests in progress up to 20 seconds to finish before it exits, and `SERVER_SHUTDOWN_TIMEOUT` changes that.

<a name="behind-a-load-balancer"></a>
### Behind a load balancer

Most production servers sit behind a load balancer that handles HTTPS. Tell Laravel to trust it, so `r.IP()` returns the visitor's address and the URLs your application generates start with `https://`:

```go
// bootstrap/app.go
Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Proxies = []string{"10.0.0.0/8"}
},
```

Not sure what to put in that list? The [trusting proxies](middleware.md#trusting-proxies) section of the middleware guide explains when it's safe to trust every proxy instead.

<a name="health-checks"></a>
### Health checks

Load balancers and uptime monitors often need a way to tell whether your application is running. The skeleton's application answers at `/up`, which responds with a `200` once your application has started. Point your load balancer's health check at this URL. If `/up` clashes with one of your routes, or your load balancer expects another path, the [routing guide](routing.md#the-health-route) shows you how to change it.

<a name="running-migrations"></a>
## Running migrations

Run your [migrations](migrations.md) as part of each deploy, before the new version starts serving requests. In production, `migrate` asks you to confirm before it runs, so pass `--force` in a deploy script:

```shell
./app migrate --force
```

If you deploy to several servers, run `migrate` from only one of them. On [Laravel Cloud](#deploying-to-laravel-cloud), you don't need to arrange this yourself: put `./app migrate --force` in your deploy commands, and Cloud runs them once for each deploy, however many instances you have.

<a name="queue-workers-and-the-scheduler"></a>
## Queue workers and the scheduler

If your application dispatches [queued jobs](queues.md), run at least one queue worker under your process manager, next to the server, as [Running workers in production](queues.md#running-workers-in-production) shows:

```shell
./app queue:work
```

A worker runs the code it was built with, so restart your workers on every deploy, just as you restart the server. `./app queue:restart` tells every worker to finish its running jobs and exit, and your process manager starts it again with the new binary.

If your application has [scheduled tasks](scheduling.md), add one cron entry that runs the scheduler every minute:

```cron
* * * * * cd /path/to/app && ./app schedule:run >> /dev/null 2>&1
```

<a name="deploying-to-laravel-cloud"></a>
## Deploying to Laravel Cloud

[Laravel Cloud](https://laravel.com/cloud) is a fully managed platform from the team behind Laravel, and it's the best way to ship and scale your Laravel Go application. Push to Git, and Cloud builds your application, runs your migrations, and rolls out the new version with no downtime.

Cloud takes care of the parts of production that are hardest to get right:

- [Autoscaling](https://laravel.com/cloud/docs/compute#autoscaling) that follows your traffic, and [scale-to-zero](https://laravel.com/cloud/docs/compute#scale-to-zero) when your application is idle, so you only pay for what you use
- [Preview environments](https://laravel.com/cloud/docs/preview-environments) for every pull request
- Managed [MySQL](https://laravel.com/cloud/docs/resources/databases/laravel-mysql) and [Postgres](https://laravel.com/cloud/docs/resources/databases/postgres) databases, and [Valkey](https://laravel.com/cloud/docs/resources/caches/valkey) caches
- [Managed queues](https://laravel.com/cloud/docs/queues) whose workers scale with the jobs waiting
- A built-in [scheduler](https://laravel.com/cloud/docs/scheduled-tasks) that runs your scheduled tasks, waking your application on time even when it has scaled to zero
- [Object storage](https://laravel.com/cloud/docs/resources/object-storage) for your application's files
- Managed [WebSocket servers](https://laravel.com/cloud/docs/resources/websockets)
- HTTPS, a global [edge network](https://laravel.com/cloud/docs/network), [logs](https://laravel.com/cloud/docs/logs), and [metrics](https://laravel.com/cloud/docs/metrics/overview), with nothing to configure

Laravel already knows how to run on Cloud. When your application starts there, it listens on the address and port Cloud gives it, with no `SERVER_HOST` or `SERVER_PORT` to set, and it [trusts Cloud's proxies](middleware.md#trusting-proxies). Each environment gets its own `APP_KEY`. When you create your Cloud environment, add your build to its build commands and your migrations to its deploy commands:

```shell
# Build commands
npm ci && npm run build
go build -o app .

# Deploy commands
./app migrate --force
```

Cloud runs your binary to serve your application. For queued jobs, set `QUEUE_CONNECTION=cloud` to use Cloud's [managed queues](queues.md#laravel-cloud).

Cloud runs your [scheduled tasks](scheduling.md) too, with no cron entry to manage. Enable the **Scheduler** toggle on your environment's App cluster, as Cloud's [scheduled tasks guide](https://laravel.com/cloud/docs/scheduled-tasks) shows, and Cloud runs `schedule:run` every minute. When your environment runs several instances, mark tasks that should run only once with [`OnOneRunner`](scheduling.md#running-on-one-runner), and set `CACHE_STORE` to a store every instance shares, such as `database`.

To deploy your first application, [get started with Laravel Cloud](https://laravel.com/cloud).
