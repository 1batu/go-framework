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
- [Testing](#testing)

<a name="creating-responses"></a>
## Creating responses

Every [handler](handlers.md) returns a `*web.Response` and an error. The `web` package has a function for each kind of response, and each returns a value you may keep changing before you return it.

<a name="text-and-json"></a>
### Text and JSON

`web.Text` returns plain text, and `web.JSON` encodes any value as JSON:

```go
package users

import "github.com/laravel/go-framework/web"

func Show(r *web.Request) (*web.Response, error) {
	return web.JSON(map[string]any{
		"name":  "Taylor",
		"roles": []string{"admin"},
	}), nil
}
```

`web.JSON` encodes structs by their `json` tags, as Go's `encoding/json` does, so a handler usually passes the value it loaded.

<a name="html"></a>
### HTML

`web.HTML` returns a string as an HTML page. Render the string with Go's `html/template`, which escapes the values you pass it. Parse the template once, when the package loads, and execute it in the handler:

```go
package welcome

import (
	_ "embed"
	"html/template"
	"strings"

	"github.com/laravel/go-framework/web"
)

//go:embed welcome.html
var source string

var page = template.Must(template.New("welcome").Parse(source))

func Show(r *web.Request) (*web.Response, error) {
	var html strings.Builder

	err := page.Execute(&html, map[string]string{
		"Name": r.Config().App.Name,
	})
	if err != nil {
		return nil, err
	}

	return web.HTML(html.String()), nil
}
```

The `//go:embed` line compiles `welcome.html` into your binary, so the template deploys with the program. The skeleton's welcome page is built this way.

<a name="created-and-no-content"></a>
### Created and no content

An API that stores something new answers with a `201`, and one that has nothing to say answers with a `204`:

```go
return web.Created(user), nil

return web.NoContent(), nil
```

<a name="status-codes-and-headers"></a>
### Status codes and headers

Chain `WithStatus` and `WithHeader` onto any response:

```go
import "net/http"

return web.JSON(report).
	WithStatus(http.StatusAccepted).
	WithHeader("X-Report-Id", report.ID), nil
```

To answer with an error status, return an error and let Laravel render it, as in `web.Abort(http.StatusNotFound)`. The [error handling guide](errors.md) explains why that's better than building the response yourself.

To set caching headers on a route, use the [`CacheHeaders` middleware](middleware.md#cache-headers).

<a name="cookies"></a>
### Cookies

`WithCookie` adds a cookie to a response. The [cookies guide](cookies.md) covers building and reading them:

```go
import "github.com/laravel/go-framework/cookie"

return web.Back().WithCookie(cookie.Forever("theme", "dark")), nil
```

<a name="redirects"></a>
## Redirects

`web.Redirect` sends the visitor to a path or a URL, and `web.Back` sends them to the page they came from, which suits a form that failed:

```go
return web.Redirect("/dashboard"), nil

return web.Back(), nil
```

`web.Back` uses the request's `Referer` header, then the last page the [session](session.md) saw, then the home page.

<a name="redirecting-to-routes"></a>
### Redirecting to routes

Redirect to a [named route](routing.md#named-routes) so the redirect follows the route when its path changes:

```go
import (
	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/web"
)

return web.RedirectRoute("users.show", urls.Params{"user": user.ID}), nil
```

Pass `nil` for a route without parameters. `WithFragment` adds the part of the URL after `#`:

```go
return web.RedirectRoute("posts.show", urls.Params{"post": post.ID}).WithFragment("comments"), nil
```

<a name="redirecting-with-flashed-session-data"></a>
### Redirecting with flashed session data

After a form succeeds, you usually redirect and show a message on the next page. `With` [flashes](session.md#flash-data) a value to the session, where the next request can read it and the one after can't:

```go
return web.RedirectRoute("profile.edit", nil).With("status", "Profile saved."), nil
```

The next page reads the message from the session:

```go
status, _ := session.Value[string](r.Session(), "status")
```

When a form fails, `WithInput` flashes what the visitor typed, so the form can [show it again](requests.md#old-input):

```go
return web.Back().WithInput(r.All()).With("error", "That email is taken."), nil
```

Both need a route with a session, so use them on `web` routes.

<a name="redirect-status-codes"></a>
### Redirect status codes

A redirect is a `302 Found` unless you say otherwise. For a page that has moved for good, set a `301` with `WithStatus`, or register a [redirect route](routing.md#redirect-routes) and write no handler:

```go
return web.Redirect("/pricing").WithStatus(http.StatusMovedPermanently), nil
```

<a name="files"></a>
## Files

<a name="file-downloads"></a>
### File downloads

`web.Download` sends a file on disk and tells the browser to save it. The second argument is the name the visitor sees, or `""` to use the file's own name:

```go
return web.Download("storage/invoices/2026-11.pdf", "invoice.pdf"), nil
```

A relative path starts at your application's [base path](configuration.md#the-base-path). A file that doesn't exist is a `404`.

To delete a temporary file once it has been sent, register the removal with the request:

```go
r.OnFinish(func() { os.Remove(path) })

return web.Download(path, "export.csv"), nil
```

<a name="file-responses"></a>
### File responses

`web.File` sends a file for the browser to show, such as an image or a PDF:

```go
return web.File("storage/reports/summary.pdf"), nil
```

Both `web.File` and `web.Download` take the content type from the file's extension. They answer range and conditional requests, so a browser can cache the file, seek within a video, and resume a download that was cut off.

> [!WARNING]
> Don't build a path from input without checking it. A path made from `r.PathValue("name")` can name any file your application can read. Look the file up by an ID you stored, or check the name against the files the visitor owns.

<a name="downloads-of-generated-content"></a>
### Downloads of generated content

When the content doesn't exist as a file, such as an export you build for the request, `web.Attachment` sends any `io.Reader` as a download. Laravel sends the content as it reads it, so the export doesn't have to fit in memory:

```go
import (
	"bytes"
	"encoding/csv"

	"github.com/laravel/go-framework/web"
)

func Export(r *web.Request) (*web.Response, error) {
	var buffer bytes.Buffer

	rows := csv.NewWriter(&buffer)
	rows.Write([]string{"name", "email"})
	rows.Write([]string{"Taylor", "taylor@example.com"})
	rows.Flush()

	return web.Attachment("users.csv", &buffer), nil
}
```

When the reader is also an `io.Closer`, such as a file or an HTTP response's body, Laravel closes it after sending.

<a name="streamed-responses"></a>
## Streamed responses

Some responses are made over time, such as an AI model's answer that arrives word by word. `web.Stream` takes a function that writes the body, and Laravel sends each write to the visitor right away:

```go
package chat

import (
	"fmt"
	"io"

	"github.com/laravel/go-framework/web"
)

func Answer(r *web.Request) (*web.Response, error) {
	words, err := assistant.Ask(r.Context(), r.String("question"))
	if err != nil {
		return nil, err
	}

	return web.Stream(func(w io.Writer) error {
		for word := range words {
			if _, err := fmt.Fprint(w, word, " "); err != nil {
				return err
			}
		}

		return nil
	}), nil
}
```

Laravel calls the function after your handler has returned and the middleware has finished. Three things follow from that order:

- Do everything that can fail before you return the stream. Once the function runs, the status and headers have been sent, so a later error can't become an error page. Laravel reports the error and cuts the response short.
- Change the session in the handler, not in the function. The session has been saved by the time the function runs.
- A write fails once the visitor has gone. Return the write's error, as the example does, and the work stops.

The route's [timeout](routing.md#timeouts) covers the handler and not the stream, so a stream may run as long as it has something to send. The response is `text/plain` unless you set the `Content-Type` header.

<a name="streamed-json-responses"></a>
### Streamed JSON responses

A long list doesn't have to fit in memory to be sent as JSON. `web.StreamJSON` takes an iterator and sends a JSON array one item at a time:

```go
import (
	"iter"

	"github.com/laravel/go-framework/web"
)

func Index(r *web.Request) (*web.Response, error) {
	var users iter.Seq[store.User] = store.EachUser(r.Context())

	return web.StreamJSON(users), nil
}
```

<a name="event-streams"></a>
### Event streams

Server-sent events let a page receive updates over one long-lived connection, which the browser reads with `EventSource`. `web.Events` takes an iterator of events:

```go
package tasks

import (
	"iter"

	"github.com/laravel/go-framework/web"
)

func Updates(r *web.Request) (*web.Response, error) {
	added := board.Subscribe(r.Context())

	return web.Events(func(yield func(web.Event) bool) {
		for task := range added {
			if !yield(web.Event{Name: "task-added", Data: task}) {
				return
			}
		}
	}), nil
}
```

An event's `Data` is sent as it is when it's a string or a `[]byte`, and as JSON otherwise. An event without a `Name` is named `update`. `ID` sets the browser's last event ID, which the browser sends back when it reconnects.

The stream ends when the events run out, the visitor leaves, or the server shuts down. Make the iterator stop when `r.Context()` is done, which the example does by subscribing with that context, or the handler's goroutine outlives the request.

When the events run out, Laravel sends one last `update` event whose data is `</stream>`, which tells the page that the stream is complete. While no event is being sent, it sends a comment every 15 seconds so that proxies keep the connection open. To change either, build a `web.EventStream` in place of calling `web.Events`. `End` sets the last event, and `NoEnd` sends none:

```go
return web.EventStream{
	Events:    events,
	KeepAlive: 30 * time.Second,
	NoEnd:     true,
}.Response(), nil
```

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
)

func TestSavingTheProfileRedirectsBack(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())

	client.Post("/profile", url.Values{"name": {"Taylor"}}).
		AssertRedirect("/profile").
		AssertSessionHas("status", "Profile saved.")

	client.Get("/api/users/1").
		AssertOK().
		AssertHeader("Content-Type", "application/json").
		AssertJSONPath("name", "Taylor")
}
```

A streamed response is read to its end before the client returns, so `AssertSee` works on a stream's whole body.
