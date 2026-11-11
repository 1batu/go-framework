package web

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/laravel/go-framework/internal/reload"
	"github.com/laravel/go-framework/internal/viewrequest"
	"github.com/laravel/go-framework/vite"
)

// View returns a response that renders a view, a templ component:
//
//	return web.View(posts.Create(tags))
//
// The view renders right after the handler returns, before the middleware
// around the route sees the response, with the request's context, so
// Laravel's helpers in package view can read the request. A view that
// fails to render makes the response a 500.
func View(c templ.Component) *Response {
	res := HTML("")
	res.view = &viewRender{component: c}
	res.pending = append(res.pending, func(r *Request, res *Response) error {
		var html bytes.Buffer
		var err error
		if len(res.view.fragments) > 0 {
			err = templ.RenderFragments(r.viewContext(), &html, res.view.component, res.view.fragments...)
		} else {
			err = res.view.component.Render(r.viewContext(), &html)
		}
		res.Body = html.Bytes()

		return err
	})

	return res
}

// Fragment makes a view response render only the view's fragments with
// the given names, which the view marks with @templ.Fragment, such as the
// form a page swaps in place after a failed submission. A name that the
// view doesn't have renders nothing. Fragment does nothing to a response
// that isn't a view.
func (res *Response) Fragment(names ...string) *Response {
	if res.view != nil {
		for _, name := range names {
			res.view.fragments = append(res.view.fragments, name)
		}
	}

	return res
}

// viewRender is what a view response renders.
type viewRender struct {
	component templ.Component
	fragments []any
}

// RenderView renders a view with the request's helpers and returns its
// HTML, for a response type of your own that wraps a page in a view.
func (r *Request) RenderView(c templ.Component) ([]byte, error) {
	var html bytes.Buffer
	if err := c.Render(r.viewContext(), &html); err != nil {
		return nil, err
	}

	return html.Bytes(), nil
}

// viewContext returns the request's context, carrying the request for the
// helpers in package view.
func (r *Request) viewContext() context.Context {
	return viewrequest.With(r.Context(), r)
}

// An ErrorPage is what an application's error view shows: the status, its
// title, such as "Not Found", and the message for the visitor, which is
// "Server Error" for a failure outside debug mode.
type ErrorPage struct {
	Status  int
	Title   string
	Message string
}

// errorView renders the application's view for an error status, or
// returns nil when it has none for the status or the view fails.
func (k *Kernel) errorView(r *Request, status int, message string) *Response {
	if k.Errors.View == nil {
		return nil
	}
	c := k.Errors.View(ErrorPage{Status: status, Title: statusText(status), Message: message})
	if c == nil {
		return nil
	}

	res := View(c)
	if err := res.finish(r); err != nil {
		k.logger().ErrorContext(r.Context(), "the error view failed, so the built-in page was shown", "status", status, "error", err)
		return nil
	}

	return res.WithStatus(status)
}

// VendorAsset returns the URL of a package's file, such as its
// stylesheet, which the application serves at /vendor/<namespace>/<name>.
// The URL ends with a hash of the file, so browsers fetch it again only
// when it changes:
//
//	r.VendorAsset("inspire", "inspire.css") // https://example.com/vendor/inspire/inspire.css?id=34b6aba934cd2bfe
//
// Views call view.VendorAsset. A file that doesn't exist gets a URL
// without a hash.
func (r *Request) VendorAsset(namespace, name string) string {
	name = strings.TrimPrefix(name, "/")
	link := r.URLs().To("vendor/" + namespace + "/" + name)
	if hash := r.state.kernel.AssetHash; hash != nil {
		if id, ok := hash(namespace, name); ok {
			link += "?id=" + id
		}
	}

	return link
}

// Vite returns the application's Vite assets: the build in the public
// directory, or the development server while it runs.
func (r *Request) Vite() *vite.Vite {
	r.state.kernel.init()

	return r.state.kernel.assets
}

// Logger returns the application's logger.
func (r *Request) Logger() *slog.Logger {
	return r.state.kernel.logger()
}

// isReloadStream reports whether r asks for the stream that reloads pages
// during development, which debug mode serves.
func (k *Kernel) isReloadStream(r *Request) bool {
	return k.config().App.Debug && r.Method == http.MethodGet && r.URL.Path == reload.Path
}

// reloadStream sends the application's version when the page connects,
// and again whenever templ changes a view's text. A page rendered at
// another version reloads.
func (k *Kernel) reloadStream(r *Request) *Response {
	base := k.config().App.BasePath

	return EventStream{NoEnd: true, Events: func(yield func(Event) bool) {
		version := reload.Version(base)
		if !yield(Event{Name: "version", Data: version}) {
			return
		}

		ticker := time.NewTicker(reload.Interval)
		defer ticker.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
				if latest := reload.Version(base); latest != version {
					version = latest
					if !yield(Event{Name: "version", Data: version}) {
						return
					}
				}
			}
		}
	}}.Response()
}
