# Installation

- [Meet Laravel](#meet-laravel)
- [Creating an application](#creating-an-application)
    - [Databases and migrations](#databases-and-migrations)
    - [Running the application](#running-the-application)
- [Running in production](#running-in-production)
    - [Health checks](#health-checks)
- [Deploying to Laravel Cloud](#deploying-to-laravel-cloud)
- [Next steps](#next-steps)

<a name="meet-laravel"></a>
## Meet Laravel

Laravel for Go is a web application framework. Every web application needs routing, middleware, sessions, cookies, a database, error pages, and tests, and Laravel provides them, so you can spend your time on what your application does.

Laravel is built on Go's `net/http` package. Your application is an `http.Handler`, and a request embeds the standard `*http.Request` and is itself a standard `context.Context`, which carries your application to every function you pass it to. The handlers and middleware that other Go libraries provide work in your application through [two small adapters](middleware.md#standard-middleware).

<a name="creating-an-application"></a>
## Creating an application

New applications start from the `laravel/go` application skeleton. It has a welcome page built with [Inertia](inertia.md) and React, an API route, migrations that create the tables for your users, feature flags, and queued jobs, and tests.

Before you begin, install Go 1.27 or later, Node.js 22.18 or later, and PostgreSQL. For now, the skeleton depends on the framework through a sibling path, so follow the [workspace setup](https://github.com/laravel/omega-workspace#setup) and work in its `go/` directory. A standalone copy won't build until you change the `replace` line in `go.mod`.

From the skeleton's directory, generate an encryption key:

```shell
go run . key:generate
```

The `key:generate` command creates your `.env` file from `.env.example` and sets `APP_KEY` in it. This key encrypts your cookies and sessions, so keep it secret. To change it later, follow the [key rotation guide](encryption.md#rotating-your-encryption-key).

Your `.env` file holds the settings that change between your machine and your servers, such as the database's address and your API keys. Keep it out of source control, because each developer and server has its own copy and it holds your secrets. The [configuration guide](configuration.md) covers `.env` and the settings Laravel reads from it.

> [!NOTE]
> The skeleton's module is always named `app`, whatever you call your project, so your imports start with `app/`. To rename it, change the `module` line in `go.mod` and the imports that use it.

<a name="databases-and-migrations"></a>
### Databases and migrations

Now that you have an application, you'll want somewhere to store its data. The skeleton's `.env` file points `DATABASE_URL` at a PostgreSQL database named `laravel` on your machine:

```ini
DATABASE_URL=postgres://postgres@127.0.0.1/laravel
```

Change the URL to match your PostgreSQL server, then run your [migrations](migrations.md) to create the tables:

```shell
go run . migrate
```

When the `laravel` database doesn't exist yet, `migrate` offers to create it. To use MySQL, MariaDB, or SQLite instead, see the [database guide](database.md#configuration).

<a name="running-the-application"></a>
### Running the application

Install the frontend's packages, then start everything your application needs while you work on it:

```shell
npm install
npm run dev
```

Your application is now running at `http://127.0.0.1:8000`, ready for [your first route](routing.md). `npm run dev` runs four processes side by side: the server, a [queue worker](queues.md#running-the-worker), the [scheduler](scheduling.md#running-the-scheduler-locally), and Vite. It restarts the first three when a `.go` file or `.env` changes, and reloads the page in your browser when you save a [view](views.md#reloading-and-deploying-views). Vite updates your pages as you edit the files in `resources/js`.

To run only the server, without Vite, run `go run .`. Pages then load the assets of your last `npm run build`. `go run .` runs the `serve` command, which is the default. To listen on another address, name the command and pass `--host` or `--port`:

```shell
go run . serve --port 8080
```

`go run . list` shows your application's other commands, such as `route:list`, which [lists your routes](routing.md#listing-your-routes), and `make:migration`.

To run your tests, use Go's own test runner, as the [testing guide](testing.md) describes:

```shell
go test ./...
```

<a name="running-in-production"></a>
## Running in production

When you're ready to deploy, build your frontend's assets, then build your application into one binary. Run your migrations with the binary, then start it:

```shell
npm run build
go build -o app .
./app migrate --force
./app
```

The binary holds your code, your [views](views.md), and the files you embed in it. Your `.env` file and the `public` and `storage` directories stay on disk, and `npm run build` writes your assets to `public/build`. Start the binary from the directory that holds them, or keep the directories elsewhere and set [`APP_BASE_PATH`](configuration.md#the-base-path). Alongside the server, keep a [queue worker](queues.md#running-workers-in-production) running to process your queued jobs. When you [schedule tasks](scheduling.md), add the scheduler's [cron entry](scheduling.md#running-the-scheduler). To serve the first visit to each page with its HTML already rendered, also run the [server-side rendering](inertia.md#server-side-rendering) server.

> [!WARNING]
> Before you deploy, check that `APP_ENV` is `production` and `APP_DEBUG` is `false`. With debug mode on, a server error's page shows the error's message, and a panic's stack, to anyone who visits it.

By default, the server listens on `127.0.0.1`, which only your own machine can reach. Set `SERVER_HOST=0.0.0.0` when a load balancer or a container's network must reach it, and [tell Laravel which proxies to trust](middleware.md#trusting-proxies). When you deploy a new version and the old process is told to stop, it gives requests in progress [20 seconds to finish](lifecycle.md#shutting-down).

When you're ready to put your application on a server, the [deployment guide](deployment.md) walks you through building, configuring, and running it in production.

<a name="health-checks"></a>
### Health checks

Load balancers and uptime monitors often need a way to tell whether your application is running. Your application answers these health checks at `/up`, which responds with a `200` once your application has started. The skeleton names the route in `bootstrap/app.go`, where you may change its path:

```go
Routes: laravel.Routes{
	Web:      routes.Web,
	API:      routes.API,
	Channels: routes.Channels,
	Health:   "/up",
},
```

Point your load balancer or monitoring service at this URL. The [routing guide](routing.md#the-health-route) covers how the health route answers.

<a name="deploying-to-laravel-cloud"></a>
## Deploying to Laravel Cloud

When you're ready to put your Laravel Go application in front of real users, [Laravel Cloud](https://laravel.com/cloud) is the best place to run it. Laravel Cloud is a fully managed deployment platform from the team behind Laravel. It deploys your application each time you push to Git and includes:

- [Autoscaling](https://laravel.com/cloud/docs/compute#autoscaling) that follows your traffic, and [scale-to-zero](https://laravel.com/cloud/docs/compute#scale-to-zero) when your application is idle, so you only pay for what you use
- [Preview environments](https://laravel.com/cloud/docs/preview-environments) for every pull request
- Managed [MySQL](https://laravel.com/cloud/docs/resources/databases/laravel-mysql) and [Postgres](https://laravel.com/cloud/docs/resources/databases/postgres) databases, and [Valkey](https://laravel.com/cloud/docs/resources/caches/valkey) caches
- [Managed queues](https://laravel.com/cloud/docs/queues) whose workers scale with the jobs waiting
- [Object storage](https://laravel.com/cloud/docs/resources/object-storage) for your application's files
- Managed [WebSocket servers](https://laravel.com/cloud/docs/resources/websockets)

Your application already knows how to run on Cloud: it listens where Cloud expects and trusts Cloud's proxies, with nothing to configure. The [deployment guide](deployment.md#deploying-to-laravel-cloud) lists the build and deploy commands to give your environment. To deploy your application, [get started with Laravel Cloud](https://laravel.com/cloud).

<a name="next-steps"></a>
## Next steps

Now that your application is running, you may be wondering what to learn next. Start with these guides to see how a Laravel application fits together:

- [Configuration](configuration.md)
- [Directory structure](structure.md)
- [Request lifecycle](lifecycle.md)
- [The context](context.md)

Then build your first pages with [routing](routing.md), [handlers](handlers.md), and [Inertia](inertia.md), store their data with [models](models.md), and [test](testing.md) them as you go.
