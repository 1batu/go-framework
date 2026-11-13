package web

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/laravel/go-framework/head"
	"github.com/laravel/go-framework/internal/reload"
	"github.com/laravel/go-framework/internal/viewrequest"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/urls"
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
		ctx := r.viewContext()
		if invalid := res.view.errors; invalid != nil {
			ctx = viewrequest.WithErrors(ctx, cmp.Or(invalid.Bag, session.DefaultBag), invalid.Fields)
		}
		rendered := &renderedView{ctx: ctx, fragments: res.view.fragments}
		// A test renders the view again after the session has dropped its
		// flash data, so it renders with the session as it is now.
		if r.state.captured != nil && r.HasSession() {
			current := r.Session()
			rendered.session = session.New(current.ID(), current.Encode())
		}
		r.state.view = rendered

		var err error
		res.Body, err = rendered.render(res.view.component)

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

// WithErrors makes a view response show a form's validation errors in
// place of the ones the session flashed, for a page that swaps the form in
// place after a failed submission rather than redirecting back:
//
//	if err := r.Validate(&form); err != nil {
//		var invalid *web.InputError
//		if !errors.As(err, &invalid) {
//			return web.Fail(err)
//		}
//		return web.View(views.PostsCreate(form)).Fragment("form").WithErrors(invalid).
//			WithStatus(http.StatusUnprocessableEntity)
//	}
//
// view.Error and view.Errors read them for the form's bag. WithErrors does
// nothing to a response that isn't a view.
func (res *Response) WithErrors(invalid *InputError) *Response {
	if res.view != nil {
		res.view.errors = invalid
	}

	return res
}

// viewRender is what a view response renders.
type viewRender struct {
	component templ.Component
	fragments []any
	errors    *InputError
}

// renderedView is how a request rendered its view: with the context the
// handler and its middleware gave the request, and the fragments asked for.
type renderedView struct {
	ctx       context.Context
	fragments []any
	// session is a copy of the session when the view rendered, kept for
	// requests that a test captured.
	session *session.Session
}

func (v *renderedView) render(c templ.Component) ([]byte, error) {
	var html bytes.Buffer
	if len(v.fragments) > 0 {
		err := templ.RenderFragments(v.ctx, &html, c, v.fragments...)
		return html.Bytes(), err
	}
	err := c.Render(v.ctx, &html)

	return html.Bytes(), err
}

// ErrNoView means the request rendered no view.
var ErrNoView = errors.New("web: the request rendered no view")

// Rerender renders c the way the request's view rendered: with the context
// the handler and its middleware gave the request, and only the same
// fragments. It works after the response is sent, so a test can render the
// view it expects and compare, as webtest's AssertRenders does. It returns
// [ErrNoView] when the request rendered no view.
func (r *Request) Rerender(c templ.Component) ([]byte, error) {
	if r.state.view == nil {
		return nil, ErrNoView
	}
	view := *r.state.view
	// The request's context ends with the request, and templ renders
	// nothing for a context that has ended.
	view.ctx = context.WithoutCancel(view.ctx)
	if view.session != nil {
		st := *r.state
		st.session = view.session
		view.ctx = viewrequest.With(view.ctx, &Request{Request: r.Request, state: &st})
	}

	return view.render(c)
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

	head.ErrorPage(r, status)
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
	link := urls.To(r, "vendor/"+namespace+"/"+name)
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
