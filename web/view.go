package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"maps"

	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/view"
	"github.com/laravel/go-framework/vite"
)

// View returns a response that renders a view from resources/views with
// data, such as a map or a struct. The name uses dots for directories, so
// admin.profile is admin/profile.html:
//
//	return web.View("posts.create", map[string]any{"tags": tags}), nil
//
// The view renders when the response is sent, so middleware may still
// change the response. A view that doesn't exist or fails to render makes
// the response a 500.
func View(name string, data any) *Response {
	res := HTML("")
	res.view = &viewRender{name: name, data: data}
	res.pending = append(res.pending, func(r *Request, res *Response) error {
		return res.renderView(r)
	})

	return res
}

// Component returns a response that renders c, such as a templ component.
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

// WithViewFuncs replaces some of a view's functions for this response, such
// as the inertia function in an Inertia page's root view. Each name must be
// one views already have.
func (res *Response) WithViewFuncs(funcs template.FuncMap) *Response {
	if res.view != nil {
		res.view.funcs = funcs
	}

	return res
}

// viewRender is what a view response renders.
type viewRender struct {
	name     string
	fragment string
	data     any
	funcs    template.FuncMap
}

func (res *Response) renderView(r *Request) error {
	views := r.state.kernel.views()
	if views == nil {
		return fmt.Errorf("web: can't render the view %s: the application has no views", res.view.name)
	}

	funcs := r.viewFuncs()
	maps.Copy(funcs, res.view.funcs)

	var html bytes.Buffer
	if err := views.Render(&html, res.view.name, res.view.fragment, res.view.data, funcs); err != nil {
		return err
	}
	res.Body = html.Bytes()

	return nil
}

// viewHelpers are the functions every view may call. Their parse-time
// versions answer as they would without a request; [Request.viewFuncs]
// binds them to one.
func viewHelpers() template.FuncMap {
	return template.FuncMap{
		"route":            func(string, ...any) (string, error) { return "", nil },
		"url":              func(string) string { return "" },
		"csrfToken":        func() string { return "" },
		"csrfField":        func() template.HTML { return "" },
		"methodField":      methodField,
		"old":              func(string, ...any) any { return nil },
		"error":            func(string, ...string) string { return "" },
		"errors":           func(...string) map[string][]string { return nil },
		"session":          func(string) any { return nil },
		"vite":             func(...string) (template.HTML, error) { return "", nil },
		"viteReactRefresh": func() template.HTML { return "" },
		"inertia":          func() template.HTML { return "" },
		"inertiaHead":      func() template.HTML { return "" },
	}
}

// viewFuncs returns the view helpers bound to r.
func (r *Request) viewFuncs() template.FuncMap {
	funcs := template.FuncMap{
		"route": func(name string, params ...any) (string, error) {
			values, err := routeParams(params)
			if err != nil {
				return "", fmt.Errorf("route %q: %w", name, err)
			}

			return r.URLs().Route(name, values)
		},
		"url": func(path string) string { return r.URLs().To(path) },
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
	}

	return funcs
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

// viteTags is the views' vite helper. Without a build, it logs why and
// leaves a comment, so a page still renders before the first npm run build,
// as in the application's tests.
func (k *Kernel) viteTags(entries ...string) (template.HTML, error) {
	tags, err := k.assets.Tags(entries...)
	if errors.Is(err, vite.ErrNoManifest) {
		k.logger().Warn("Vite has no build, so pages load no assets: run npm run build, or npm run dev", "error", err)
		return "<!-- Vite manifest not found -->", nil
	}

	return tags, err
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
