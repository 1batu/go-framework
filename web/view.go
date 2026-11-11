package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"maps"
	"strings"

	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/view"
	"github.com/laravel/go-framework/vite"
)

// View returns a response that renders a view from resources/views with
// data, such as a map or a struct. The name uses dots for directories, so
// admin.profile is admin/profile.html:
//
//	return web.View("posts.create", map[string]any{"tags": tags})
//
// The view renders right after the handler returns, before the middleware
// around the route sees the response. A view that doesn't exist or fails to
// render makes the response a 500.
func View(name string, data any) *Response {
	res := HTML("")
	res.view = &viewRender{name: name, data: data}
	res.pending = append(res.pending, func(r *Request, res *Response) error {
		html, err := r.render(res.view.name, res.view.fragment, res.view.data)
		res.Body = html

		return err
	})

	return res
}

// Component returns a response that renders c, such as a templ component,
// with the request's context right after the handler returns.
func Component(c interface {
	Render(ctx context.Context, w io.Writer) error
}) *Response {
	res := HTML("")
	res.pending = append(res.pending, func(r *Request, res *Response) error {
		var html bytes.Buffer
		if err := c.Render(r.Context(), &html); err != nil {
			return err
		}
		res.Body = html.Bytes()

		return nil
	})

	return res
}

// Fragment makes a view response render only one of the view's {{define}}
// blocks, such as the form a page swaps in place after a failed submission.
// It does nothing to a response that isn't a view.
func (res *Response) Fragment(name string) *Response {
	if res.view != nil {
		res.view.fragment = name
	}

	return res
}

// viewRender is what a view response renders.
type viewRender struct {
	name     string
	fragment string
	data     any
}

// RenderView renders a view with the request's helpers and returns its
// HTML, for a response type of your own that wraps a page in a view.
func (r *Request) RenderView(name string, data any) ([]byte, error) {
	return r.render(name, "", data)
}

func (r *Request) render(name, fragment string, data any) ([]byte, error) {
	views := r.state.kernel.views()
	if views == nil {
		return nil, fmt.Errorf("web: can't render the view %s: the application has no views", name)
	}

	var html bytes.Buffer
	if err := views.Render(&html, name, fragment, data, helpersFor(r)); err != nil {
		return nil, err
	}

	return html.Bytes(), nil
}

// newViewEngine returns the engine for the application's views, or nil when
// it has none. Parsing a view needs only the helpers' names, so views parse
// with helpers bound to no request, and each render binds them to its own
// with [helpersFor].
func (k *Kernel) newViewEngine() *view.Engine {
	if k.Views == nil && len(k.ViewNamespaces) == 0 {
		return nil
	}

	funcs := helpersFor(nil)
	maps.Copy(funcs, k.ViewFuncs)

	return &view.Engine{FS: k.Views, Namespaces: k.ViewNamespaces, Funcs: funcs, Reload: k.Config.App.Debug}
}

// helpersFor returns the view helpers bound to r.
func helpersFor(r *Request) template.FuncMap {
	return template.FuncMap{
		"route": func(name string, params ...any) (string, error) {
			values, err := routeParams(params)
			if err != nil {
				return "", fmt.Errorf("route %q: %w", name, err)
			}

			return r.URLs().Route(name, values)
		},
		"url":         func(path string) string { return r.URLs().To(path) },
		"vendorAsset": func(namespace, name string) string { return r.VendorAsset(namespace, name) },
		"csrfToken": func() string {
			if !r.HasSession() {
				return ""
			}
			return r.Session().Token()
		},
		"csrfField": func() template.HTML {
			if !r.HasSession() {
				return ""
			}
			return template.HTML(`<input type="hidden" name="_token" value="` + template.HTMLEscapeString(r.Session().Token()) + `">`)
		},
		"methodField": methodField,
		"old": func(key string, fallback ...any) any {
			if r.HasSession() {
				if value := r.Session().OldInput(key); value != nil {
					return value
				}
			}
			if len(fallback) > 0 {
				return fallback[0]
			}
			return nil
		},
		"error": func(field string, bag ...string) string {
			if messages := r.flashedErrors(bag)[field]; len(messages) > 0 {
				return messages[0]
			}
			return ""
		},
		"errors": func(bag ...string) map[string][]string { return r.flashedErrors(bag) },
		"session": func(key string) any {
			if !r.HasSession() {
				return nil
			}
			return r.Session().Get(key)
		},
		"vite": func(entries ...string) (template.HTML, error) {
			tags, err := r.Vite().Tags(entries...)
			// Without a build, a page still renders, as in the
			// application's tests, with a comment that says why.
			if errors.Is(err, vite.ErrNoManifest) {
				r.state.kernel.logger().Warn("Vite has no build, so pages load no assets: run npm run build, or npm run dev", "error", err)
				return "<!-- Vite manifest not found -->", nil
			}
			return tags, err
		},
		"viteReactRefresh": func() template.HTML { return r.Vite().ReactRefresh() },
	}
}

func (r *Request) flashedErrors(bag []string) map[string][]string {
	if !r.HasSession() {
		return nil
	}
	name := ""
	if len(bag) > 0 {
		name = bag[0]
	}

	return r.Session().Errors(name)
}

// routeParams reads the route helper's parameters: one urls.Params or map,
// or names and values in pairs, as in {{route "users.show" "user" .ID}}.
func routeParams(params []any) (urls.Params, error) {
	if len(params) == 1 {
		switch values := params[0].(type) {
		case urls.Params:
			return values, nil
		case map[string]any:
			return values, nil
		}
	}
	if len(params)%2 != 0 {
		return nil, errors.New("pass the parameters as names and values in pairs, or as one urls.Params")
	}

	values := urls.Params{}
	for i := 0; i < len(params); i += 2 {
		key, ok := params[i].(string)
		if !ok {
			return nil, fmt.Errorf("the parameter name %v isn't a string", params[i])
		}
		values[key] = params[i+1]
	}

	return values, nil
}

// methodField returns the hidden field that makes a form's POST act as
// another method, such as PUT or DELETE.
func methodField(method string) template.HTML {
	return template.HTML(`<input type="hidden" name="_method" value="` + template.HTMLEscapeString(method) + `">`)
}

// errorView renders the application's view for an error status, such as
// errors/404.html, or returns nil when it has none or it fails.
func (k *Kernel) errorView(r *Request, status int, message string) *Response {
	views := k.views()
	name := fmt.Sprintf("errors.%d", status)
	if views == nil || !views.Exists(name) {
		return nil
	}

	res := View(name, map[string]any{"status": status, "title": statusText(status), "message": message})
	if err := res.finish(r); err != nil {
		k.logger().ErrorContext(r.Context(), "the error view failed, so the built-in page was shown", "view", name, "error", err)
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
// Views call it as {{vendorAsset "inspire" "inspire.css"}}. A file that
// doesn't exist gets a URL without a hash.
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

// views returns the application's view engine, or nil when it has no views.
func (k *Kernel) views() *view.Engine {
	k.init()

	return k.viewEngine
}
