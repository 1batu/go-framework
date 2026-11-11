// Package view holds Laravel's helpers for views, which are templ
// components. Each helper takes the context that templ gives every
// component as ctx, and reads the request the view renders for:
//
//	templ Create(post models.Post) {
//		<form method="POST" action={ view.Route(ctx, "posts.update", "post", post.ID) }>
//			@view.CSRFField()
//			@view.MethodField("PUT")
//			<input name="title" value={ view.Old(ctx, "title", post.Title) }/>
//			if message := view.Error(ctx, "title"); message != "" {
//				<p class="error">{ message }</p>
//			}
//		</form>
//	}
//
// The helpers work in components that web.View and Request.RenderView
// render. Elsewhere they panic, since there is no request to read.
package view

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/a-h/templ"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/internal/reload"
	"github.com/laravel/go-framework/internal/viewrequest"
	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/vite"
	"github.com/laravel/go-framework/web"
)

// request returns the request ctx renders a view for.
func request(ctx context.Context, helper string) *web.Request {
	r, ok := viewrequest.From(ctx).(*web.Request)
	if !ok {
		panic(fmt.Sprintf("view: %s needs the request, but the component isn't rendering for one: render it with web.View or Request.RenderView", helper))
	}

	return r
}

// Config returns the application's configuration, as in
// { view.Config(ctx).App.Name }.
func Config(ctx context.Context) *config.Config {
	return request(ctx, "Config").Config()
}

// URL returns the full URL of a path in the application.
func URL(ctx context.Context, path string) string {
	return request(ctx, "URL").URLs().To(path)
}

// Route returns the URL of a named route. Give the parameters as names and
// values in pairs, or as one urls.Params:
//
//	<a href={ view.Route(ctx, "posts.show", "post", post.ID) }>{ post.Title }</a>
//
// A parameter that isn't in the route's path goes in the query string. A
// route that doesn't exist, or a missing parameter, fails the render.
func Route(ctx context.Context, name string, params ...any) (string, error) {
	values, err := routeParams(params)
	if err != nil {
		return "", fmt.Errorf("view: route %q: %w", name, err)
	}

	return request(ctx, "Route").URLs().Route(name, values)
}

// routeParams reads Route's parameters: one urls.Params or map, or names
// and values in pairs.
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

// VendorAsset returns the URL of a file that a package serves, such as its
// stylesheet, with a hash of the file so browsers fetch it again only when
// it changes:
//
//	<link rel="stylesheet" href={ view.VendorAsset(ctx, "inspire", "inspire.css") }/>
func VendorAsset(ctx context.Context, namespace, name string) string {
	return request(ctx, "VendorAsset").VendorAsset(namespace, name)
}

// CSRFToken returns the session's CSRF token, for JavaScript that sends it
// in an X-CSRF-TOKEN header. It's empty on a route without a session.
func CSRFToken(ctx context.Context) string {
	r := request(ctx, "CSRFToken")
	if !r.HasSession() {
		return ""
	}

	return r.Session().Token()
}

// CSRFField renders the hidden _token field that a form posting to the
// application needs. It renders nothing on a route without a session.
func CSRFField() templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		token := CSRFToken(ctx)
		if token == "" {
			return nil
		}
		_, err := io.WriteString(w, `<input type="hidden" name="_token" value="`+templ.EscapeString(token)+`" autocomplete="off">`)

		return err
	})
}

// MethodField renders the hidden _method field that makes a form's POST
// act as another method, such as PUT or DELETE.
func MethodField(method string) templ.Component {
	return templ.Raw(`<input type="hidden" name="_method" value="` + templ.EscapeString(method) + `">`)
}

// Old returns the value the user submitted for a field before a failed
// validation, or else the fallback. Name a nested field with dots, as in
// address.city. Password fields are never kept.
func Old(ctx context.Context, field string, fallback ...string) string {
	r := request(ctx, "Old")
	if r.HasSession() {
		// A field the user emptied is present as nil, and stays empty
		// rather than showing the fallback again.
		if value, ok := r.Session().OldInput(field); ok {
			switch value := value.(type) {
			case nil:
				return ""
			case string:
				return value
			default:
				return fmt.Sprint(value)
			}
		}
	}
	if len(fallback) > 0 {
		return fallback[0]
	}

	return ""
}

// Error returns a field's first validation error, or "" when it has none.
// On a page with several forms, name the form's bag second.
func Error(ctx context.Context, field string, bag ...string) string {
	if messages := Errors(ctx, bag...).Messages(field); len(messages) > 0 {
		return messages[0]
	}

	return ""
}

// Errors returns every field's validation errors, from the default bag or
// the one named, in the order the form declares its fields.
func Errors(ctx context.Context, bag ...string) validation.Errors {
	r := request(ctx, "Errors")
	if !r.HasSession() {
		return nil
	}

	name := ""
	if len(bag) > 0 {
		name = bag[0]
	}

	return r.Session().Errors(name)
}

// Session returns a value from the session, such as a flashed status
// message, or nil when it's missing or the route has no session.
func Session(ctx context.Context, key string) any {
	r := request(ctx, "Session")
	if !r.HasSession() {
		return nil
	}

	return r.Session().Get(key)
}

// Vite renders the tags that load Vite entry points: from the development
// server while npm run dev runs, and otherwise from the build in
// public/build. Without a build, it renders a comment and logs a warning,
// so pages still render, as in tests.
//
// While the development server runs in debug mode, the page also reloads
// when the application restarts, and when templ changes a view's text.
func Vite(entries ...string) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		r := request(ctx, "Vite")
		tags, err := r.Vite().Tags(entries...)
		html := string(tags)
		if errors.Is(err, vite.ErrNoManifest) {
			r.Logger().WarnContext(ctx, "Vite has no build, so pages load no assets: run npm run build, or npm run dev", "error", err)
			html = "<!-- Vite manifest not found -->"
		} else if err != nil {
			return err
		}

		if _, hot := r.Vite().HotURL(); hot && r.Config().App.Debug {
			html += reload.Script(r.Config().App.BasePath)
		}
		_, err = io.WriteString(w, html)

		return err
	})
}

// ViteReactRefresh renders React Fast Refresh's preamble while Vite's
// development server runs, and nothing otherwise. Place it before Vite.
func ViteReactRefresh() templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		_, err := io.WriteString(w, string(request(ctx, "ViteReactRefresh").Vite().ReactRefresh()))

		return err
	})
}

// Merge returns a component's attributes with its defaults: the class and
// style it's given add to the defaults, and any other attribute replaces
// its default. Spread the result on the component's element:
//
//	templ Button(attrs templ.Attributes) {
//		<button { view.Merge(attrs, templ.Attributes{"type": "button", "class": "btn"})... }>
//			{ children... }
//		</button>
//	}
//
// A true value renders the attribute's bare name, as in disabled, and
// false leaves it out.
func Merge(attrs, defaults templ.Attributes) templ.Attributes {
	merged := templ.Attributes{}
	for name, value := range defaults {
		merged[name] = value
	}
	for name, value := range attrs {
		if def, ok := merged[name]; ok && (name == "class" || name == "style") {
			separator := " "
			if name == "style" {
				separator = "; "
			}
			merged[name] = strings.TrimSuffix(fmt.Sprint(def), ";") + separator + fmt.Sprint(value)
			continue
		}
		merged[name] = value
	}

	return merged
}
