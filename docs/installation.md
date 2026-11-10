# Installation

- [Meet Laravel](#meet-laravel)
- [Creating an application](#creating-an-application)
    - [Running the application](#running-the-application)
- [Running in production](#running-in-production)
- [Next steps](#next-steps)

<a name="meet-laravel"></a>
## Meet Laravel

Laravel for Go is a web application framework. Every web application needs routing, middleware, sessions, cookies, error pages, and tests, and Laravel provides them, so you can spend your time on what your application does.

Laravel is built on Go's `net/http` package. Your application is an `http.Handler`, a request embeds the standard `*http.Request`, and a request's context is the standard `context.Context`. The handlers and middleware that other Go libraries provide work in your application through [two small adapters](middleware.md#standard-middleware).

<a name="creating-an-application"></a>
## Creating an application

New applications start from the `laravel/go` application skeleton, which has a welcome page built with [Inertia](inertia.md) and React, an API route, and a test for each.

Before you begin, install Go 1.27 or later and Node.js 22.18 or later. For now, the skeleton depends on the framework through a sibling path, so follow the [workspace setup](https://github.com/laravel/omega-workspace#setup) and work in its `go/` directory. A standalone copy won't build until you change the `replace` line in `go.mod`.

From the skeleton's directory, create your `.env` file and generate an encryption key:

```shell
cp .env.example .env
go run . key:generate
```

The `key:generate` command sets `APP_KEY` in your `.env` file. This key encrypts your cookies and sessions, so keep it secret. To change it later, follow the [key rotation guide](encryption.md#rotating-your-encryption-key).

Your `.env` file holds the settings that change between your machine and your servers, such as the application's URL and its API keys. Keep it out of source control, because each developer and server has its own copy and it holds your secrets. The [configuration guide](configuration.md) covers `.env` and the settings Laravel reads from it.

> [!NOTE]
> The skeleton's module is always named `app`, whatever you call your project, so your imports start with `app/`. To rename it, change the `module` line in `go.mod` and the imports that use it.

<a name="running-the-application"></a>
### Running the application

Install the frontend's packages, then start your application and Vite's development server together from the skeleton's directory:

```shell
npm install
npm run dev
```

Your application is now running at `http://127.0.0.1:8000`, ready for [your first route](routing.md). `npm run dev` restarts your application when a `.go` file or `.env` changes, and Vite updates your pages in the browser as you edit the files in `resources/js`.

To run only the server, without Vite, run `go run .`. Pages then load the assets of your last `npm run build`. `go run .` runs the `serve` command, which is the default. To listen on another address, name the command and pass `--host` or `--port`:

```shell
go run . serve --port 8080
```

Your application has two more commands. `go run . route:list` [lists your routes](routing.md#listing-your-routes), and `go run . help` lists the commands.

To run your tests, use Go's own test runner, as the [testing guide](testing.md) describes:

```shell
go test ./...
```

<a name="running-in-production"></a>
## Running in production

When you're ready to deploy, build your frontend's assets, then build your application into one binary and run it:

```shell
npm run build
go build -o app .
./app
```

The binary holds your code and the files you embed in it. Your `.env` file and the `public`, `resources/views`, and `storage` directories stay on disk, and `npm run build` writes your assets to `public/build`. To serve the first visit to each page with its HTML already rendered, also run the [server-side rendering](inertia.md#server-side-rendering) server. Start the binary from the directory that holds them, or tell it where `public` and `storage` are with [`APP_BASE_PATH`](configuration.md#the-base-path).

> [!WARNING]
> Before you deploy, check that `APP_ENV` is `production` and `APP_DEBUG` is `false`. With debug mode on, a server error's page shows the error's message and type, and a panic's stack, for anyone to see.

By default, the server listens on `127.0.0.1`, which only your own machine can reach. Set `SERVER_HOST=0.0.0.0` when a load balancer or a container's network must reach it, and [tell Laravel which proxies to trust](middleware.md#trusting-proxies).

The skeleton includes a [health route](routing.md#the-health-route) at `/up` for your load balancer. When the server is told to stop, it gives requests in progress [20 seconds to finish](lifecycle.md#shutting-down).

<a name="next-steps"></a>
## Next steps

Now that your application is running, you may be wondering what to learn next. Start with these guides to see how a Laravel application fits together:

- [Configuration](configuration.md)
- [Directory structure](structure.md)
- [Request lifecycle](lifecycle.md)

Then build your first pages with [routing](routing.md), [handlers](handlers.md), and [Inertia](inertia.md), and [test](testing.md) them as you go.
