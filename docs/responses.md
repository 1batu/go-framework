# Responses

- [Creating responses](#creating-responses)
    - [Text and JSON](#text-and-json)
    - [HTML](#html)
    - [Created and no content](#created-and-no-content)
    - [Status codes and headers](#status-codes-and-headers)
    - [Cookies](#cookies)
- [Redirects](#redirects)
    - [Redirecting to routes](#redirecting-to-routes)
    - [Redirecting with flashed session data](#redirecting-with-flashed-session-data)
    - [Redirect status codes](#redirect-status-codes)
- [Files](#files)
    - [File downloads](#file-downloads)
    - [File responses](#file-responses)
    - [Downloads of generated content](#downloads-of-generated-content)
- [Streamed responses](#streamed-responses)
    - [Streamed JSON responses](#streamed-json-responses)
    - [Event streams](#event-streams)
- [Responses of your own](#responses-of-your-own)
- [Testing](#testing)

<a name="creating-responses"></a>
## Creating responses

Every [handler](handlers.md) returns a `*web.Response`, whether it shows a page, answers an API client with JSON, or sends a file. The `web` package has a function for each kind of response, and each returns a value you may keep changing before you return it.

<a name="text-and-json"></a>
### Text and JSON

`web.Text` returns plain text, and `web.JSON` encodes any value as JSON:

```go
package posts

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Show(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(post)
}
```

`web.JSON` encodes structs by their `json` tags, so a handler usually passes the model it loaded. A map works too, as in `web.JSON(map[string]any{"status": "ok"})`.

<a name="html"></a>
### HTML

`web.HTML` returns a string as an HTML page, such as a fragment that another library rendered:

```go
return web.HTML("<p>Your order has shipped.</p>")
```

`web.HTML` sends the string as it is, so escape any value you put in it. For a whole page, return a [view](views.md), which escapes every value for you, or an [Inertia page](inertia.md), as the skeleton's welcome page does:

```go
return web.View(views.PostsShow(post))
```

<a name="created-and-no-content"></a>
### Created and no content

An API that stores something new answers with a `201`, and one that has nothing to say answers with a `204`:

```go
return web.Created(post)

return web.NoContent()
```

<a name="status-codes-and-headers"></a>
### Status codes and headers

Chain `WithStatus` and `WithHeader` onto any response:

```go
import "net/http"

return web.JSON(post).
	WithStatus(http.StatusAccepted).
	WithHeader("X-Post-Version", "2")
```

`WithHeader` replaces any header of the same name, including one the response sets itself, such as a file's `Content-Type`. A response's `Header` field is a standard `http.Header`, so `res.Header.Add` adds a second value instead.

To answer with an error status, return `web.Abort(http.StatusNotFound)` or `web.Fail(err)`, and let Laravel render the [error](errors.md) as a page or JSON, whichever the request expects. Headers and cookies that you chain onto an error are sent with its page or JSON:

```go
return web.Abort(http.StatusServiceUnavailable).WithHeader("Retry-After", "60")
```

To set caching headers on a route, use the [`CacheHeaders` middleware](middleware.md#cache-headers).

<a name="cookies"></a>
### Cookies

`WithCookie` adds a cookie to a response, and `WithoutCookie` removes one from the browser. The [cookies guide](cookies.md) covers building and reading them:

```go
import "github.com/laravel/go-framework/cookie"

return web.Back().WithCookie(cookie.Forever("theme", "dark"))

return web.Back().WithoutCookie("theme")
```

<a name="redirects"></a>
## Redirects

`web.Redirect` sends the visitor to a path or a URL, and `web.Back` sends them to the page they came from, which suits a form that failed:

```go
return web.Redirect("/dashboard")

return web.Back()
```

<a name="redirecting-to-routes"></a>
### Redirecting to routes

Redirect to a [named route](routing.md#named-routes) so the redirect follows the route when its path changes. Give the route's parameters as names and values in pairs:

```go
import "github.com/laravel/go-framework/web"

return web.RedirectRoute("posts.show", "post", post.ID)
```

`WithFragment` adds the part of the URL after `#`:

```go
return web.RedirectRoute("posts.show", "post", post.ID).WithFragment("comments")
```

<a name="redirecting-with-flashed-session-data"></a>
### Redirecting with flashed session data

After a form succeeds, you usually redirect and show a message on the next page. `With` [flashes](session.md#flash-data) a value to the session, where the next request can read it and the one after can't:

```go
return web.RedirectRoute("profile.edit").With("status", "Profile saved.")
```

The next page reads the message from the session:

```go
import "github.com/laravel/go-framework/session"

status, _ := session.Value[string](r.Session(), "status")
```

When a form fails, `WithInput` flashes what the visitor typed, so the form can [show it again](requests.md#old-input):

```go
return web.Back().WithInput(r.All()).With("error", "That email is taken.")
```

Both need a session, so use them on `web` routes.

<a name="redirect-status-codes"></a>
### Redirect status codes

A redirect is a `302 Found` unless you say otherwise. For a page that has moved for good, set a `301` with `WithStatus`, or register a [redirect route](routing.md#redirect-routes) and write no handler:

```go
return web.Redirect("/pricing").WithStatus(http.StatusMovedPermanently)
```

Inertia needs a `303` after a `PUT`, `PATCH`, or `DELETE` request, and Laravel [changes the status for you](inertia.md).

<a name="files"></a>
## Files

<a name="file-downloads"></a>
### File downloads

`web.Download` sends a file on disk and tells the browser to save it. The second argument is the name the visitor sees, or `""` to use the file's own name:

```go
return web.Download("storage/invoices/2026-11.pdf", "invoice.pdf")
```

A relative path starts at your application's [base path](configuration.md#the-base-path), and a file that doesn't exist is a `404`.

<a name="file-responses"></a>
### File responses

`web.File` sends a file for the browser to show, such as an image or a PDF:

```go
return web.File("storage/reports/summary.pdf")
```

Both `web.File` and `web.Download` take the content type from the file's extension, and answer range requests, so a browser can seek within a video and resume a download that was cut off. When a file has no extension, set its type yourself:

```go
return web.File("storage/avatars/"+strconv.FormatInt(user.ID, 10)).WithHeader("Content-Type", "image/png")
```

For a file you wrote only for this response, such as a temporary export, remove it once it's sent with `r.OnFinish`:

```go
r.OnFinish(func() { os.Remove(path) })

return web.Download(path, "export.zip")
```

For a file on one of your [storage disks](filesystem.md), including S3, use `web.DiskFile` and `web.DiskDownload`, which take the disk and the file's path on it:

```go
return web.DiskDownload(r.Storage(), "invoices/2026-11.pdf", "invoice.pdf")
```

> [!NOTE]
> Laravel serves the files in your `public` directory without a route. `web.File` and `web.Download` are for files that your handlers decide to serve, after any checks the route needs.

> [!WARNING]
> Don't build a path from input without checking it. A path made from `r.PathValue("name")` can name any file your application can read. Look the file up by an ID you stored, or check the name against the files the visitor owns.

<a name="downloads-of-generated-content"></a>
### Downloads of generated content

To offer content your application makes as a download, such as a CSV export, you don't need to write it to disk first. `web.Attachment` sends any `io.Reader` as a download, with its content type taken from the name:

```go
return web.Attachment("report.csv", strings.NewReader(csv))
```

It also passes on content from another service. This handler sends an invoice PDF that a billing service returns, and Laravel closes the service's response body once it has sent it:

```go
import (
	"net/http"

	"github.com/laravel/go-framework/web"
)

func Download(r *web.Request) *web.Response {
	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, "https://billing.example.com/invoices/7.pdf", nil)
	if err != nil {
		return web.Fail(err)
	}

	invoice, err := http.DefaultClient.Do(request)
	if err != nil {
		return web.Fail(err)
	}

	return web.Attachment("invoice.pdf", invoice.Body)
}
```

For an export too large to hold in memory, use [`web.StreamDownload`](#streamed-responses), which writes the file as it's sent.

<a name="streamed-responses"></a>
## Streamed responses

Some responses are too large to build in memory, such as an export of every post, or are made over time. `web.Stream` takes a function that writes the body, and Laravel sends each write to the visitor as it happens:

```go
package posts

import (
	"encoding/csv"
	"io"
	"strconv"

	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Export(r *web.Request) *web.Response {
	posts := model.Query[models.Post](r.DB()).LazyByID(r.Context(), 1000)

	return web.Stream(func(w io.Writer) error {
		rows := csv.NewWriter(w)
		for post, err := range posts {
			if err != nil {
				return err
			}
			if err := rows.Write([]string{strconv.FormatInt(post.ID, 10), post.Title}); err != nil {
				return err
			}
		}

		rows.Flush()

		return rows.Error()
	}).WithHeader("Content-Type", "text/csv")
}
```

To have the browser save the stream as a file, such as `posts.csv`, use `web.StreamDownload` in place of `web.Stream`. It takes the file's name first, and the same function:

```go
return web.StreamDownload("posts.csv", func(w io.Writer) error {
	// Write the rows as above...

	return nil
})
```

Laravel calls the function after your handler has returned and the middleware has finished, so keep these in mind:

- Once the function runs, the status and headers have been sent, so an error can't become an error page. Laravel reports it and cuts the response short. Check what you can, such as the visitor's permissions, before you return the stream.
- Change the session in the handler, not in the function, because the session has been saved by the time the function runs.
- A write fails once the visitor has gone. Return the write's error, as the example does, and the work stops.

The route's [timeout](routing.md#timeouts) covers the handler and not the stream, so a stream may run as long as it has something to send.

On the frontend, the `useStream` hook of `@laravel/stream-react` and `@laravel/stream-vue` reads a streamed response as it arrives. Install the package for your frontend:

```shell
npm install @laravel/stream-react
```

`useStream` sends a `POST` request, so register the route with `route.Post` in your `web` routes. The hook sends the CSRF token from the `XSRF-TOKEN` cookie that the `web` group sets. Call `send` to start the request, and `data` grows as each chunk arrives:

```tsx
import { useStream } from "@laravel/stream-react";

export default function Deploy() {
    const { data, isStreaming, send } = useStream("/deploy");

    return (
        <div>
            <pre>{data}</pre>
            <button onClick={() => send({})} disabled={isStreaming}>
                Deploy
            </button>
        </div>
    );
}
```

<a name="streamed-json-responses"></a>
### Streamed JSON responses

A long list doesn't have to fit in memory to be sent as JSON. `web.StreamJSON` takes an iterator, such as a model query's [`LazyByID`](models.md#chunking-and-streaming), and sends a JSON array one item at a time:

```go
import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Index(r *web.Request) *web.Response {
	return web.StreamJSON(model.Query[models.User](r.DB()).LazyByID(r.Context(), 500))
}
```

When a query fails part way, Laravel reports the error and cuts the response short, so the client can tell the list is incomplete.

To wrap the list in an object, build a `web.JSONStream` with a `Key`:

```go
return web.JSONStream[models.User]{
	Items: model.Query[models.User](r.DB()).LazyByID(r.Context(), 500),
	Key:   "users",
}.Response() // {"users":[{"id":1,...},...]}
```

On the frontend, the `useJsonStream` hook reads the response as `useStream` does, and parses the JSON once the stream finishes.

<a name="event-streams"></a>
### Event streams

Server-sent events let a page receive updates over one long-lived connection, such as a dashboard that shows how many posts there are as writers publish them. The browser reads them with `EventSource`, and `web.Events` takes an iterator of events:

```go
package posts

import (
	"time"

	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Count(r *web.Request) *web.Response {
	return web.Events(func(yield func(web.Event) bool) {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()

		for {
			count, err := model.Query[models.Post](r.DB()).Count(r.Context())
			if err != nil || !yield(web.Event{Name: "count", Data: count}) {
				return
			}

			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
			}
		}
	})
}
```

An event's `Data` is sent as it is when it's a string or a `[]byte`, and as JSON otherwise. A [view](views.md) is rendered as HTML, so a page can add a row as each post is published, as in `web.Event{Name: "post-published", Data: views.PostRow(post)}`. The stream ends when the iterator returns. Make the iterator stop when `r.Context()` is done, as the example does, or it keeps running after the visitor leaves.

An event without a `Name` is an `update` event, which the `useEventStream` hook of `@laravel/stream-react` and `@laravel/stream-vue` reads. The hook sends a `GET` request, as `EventSource` does, and joins the events' data in `message` as they arrive:

```tsx
import { useEventStream } from "@laravel/stream-react";

export default function Summary() {
    const { message } = useEventStream("/posts/summary");

    return <p>{message}</p>;
}
```

<a name="responses-of-your-own"></a>
## Responses of your own

When several handlers build the same kind of response, give it a function of its own that returns a `*web.Response`. Handlers call it and may chain onto the result as they would onto any other response:

```go
package responses

import (
	"net/http"

	"github.com/laravel/go-framework/web"
)

// Accepted answers a request whose work was queued.
func Accepted(value any) *web.Response {
	return web.JSON(value).WithStatus(http.StatusAccepted)
}
```

A response that needs the request, such as its session, finishes with `Then`, which Laravel calls with the request once the handler returns.

<a name="testing"></a>
## Testing

The [test client](testing.md) returns each response with assertions for its status, headers, and body:

```go
package routes_test

import (
	"net/url"
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
	"app/services"
)

func TestSavingTheProfileRedirectsBack(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options(services.Services{}))

	client.Post("/profile", url.Values{"name": {"Taylor"}}).
		AssertRedirect("/profile").
		AssertSessionHas("status", "Profile saved.")

	client.Get("/api/users/1").
		AssertOK().
		AssertHeader("Content-Type", "application/json").
		AssertJSONPath("name", "Taylor")
}
```

The client reads a streamed response to its end before it returns, so `AssertSee` checks a stream's whole body.
