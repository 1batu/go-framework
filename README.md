# Laravel for Go

A Go web framework that keeps Laravel's conventions and developer experience. This module is the framework. New applications start from the [`laravel/go`](../go) skeleton.

Laravel for Go is built on Go's `net/http` package. Your application is an `http.Handler`, a request embeds the standard `*http.Request`, and standard handlers and middleware from other Go libraries work in it. Applications program against Laravel's own API: its router, requests, responses, middleware, errors, and test client.

```go
package routes

import (
	"net/http"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", home).Name("home")
	route.Post("/users", store).Name("users.store")
}

func home(r *web.Request) *web.Response {
	return web.Text("Welcome to Laravel for Go")
}

func store(r *web.Request) *web.Response {
	name := r.String("name")
	if name == "" {
		return web.Abort(http.StatusUnprocessableEntity)
	}

	// ...

	return web.RedirectRoute("home")
}
```

```go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
	"app/services"
)

func TestUsersCanBeCreated(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options(services.Services{}))

	client.PostJSON("/users", map[string]string{"name": "Taylor"}).AssertRedirect("/")
}
```

## Documentation

The [documentation](docs/README.md) covers the framework, from [installation](docs/installation.md) and [routing](docs/routing.md) to [middleware](docs/middleware.md), [validation](docs/validation.md), [views](docs/views.md), [Inertia](docs/inertia.md), [sessions](docs/session.md), [encryption](docs/encryption.md), and [testing](docs/testing.md).

The framework has the HTTP layer, validation, views, and Inertia today. The documentation's [What's next](docs/README.md#whats-next) section lists what isn't built yet.

## Development

The module needs Go 1.27 or later.

```bash
gofmt -l .
go vet ./...
go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 ./...
go test -race ./...
```

`gofmt -l .` lists the files that aren't formatted, so it must print nothing.

Encrypted payloads, encrypted and signed cookies, and signed URLs use the same formats as Laravel's PHP framework, so the two can read each other's values with a shared `APP_KEY`. The tests in `crypt`, `cookie`, and `urls` check those formats against values that the PHP framework produced. Don't change a format without changing both frameworks.
