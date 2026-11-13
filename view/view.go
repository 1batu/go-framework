// Package view holds Laravel's helpers for views, which are templ
// components. Each helper reads the request the view renders for from the
// context that templ gives every component as ctx:
//
//	templ Create(post models.Post) {
//		<form method="POST" action={ urls.Route(ctx, "posts.update", "post", post.ID) }>
//			@view.CSRFField()
//			@view.MethodField("PUT")
//			<input name="title" value={ view.Old(ctx, "title", post.Title) }/>
//			if message := view.Error(ctx, "title"); message != "" {
//				<p class="error">{ message }</p>
//			}
//		</form>
//	}
//
// The helpers that read the request, such as CSRFField and Old, work in
// components that web.View renders, and that Render renders with a
// request. A mail view, or a view that a job renders, has no request, so
// they panic in it. Vite, ViteReactRefresh, and VendorAsset need only the
// application, so they work in any view. Any view may build URLs with
// package urls, as in the example above, and read the configuration with
// config.From(ctx).
package view

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"strings"

	"github.com/a-h/templ"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/head"
	"github.com/laravel/go-framework/internal/reload"
	"github.com/laravel/go-framework/internal/scope"
	"github.com/laravel/go-framework/internal/viewrequest"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/vite"
	"github.com/laravel/go-framework/web"
)

// request returns the request ctx renders a view for.
func request(ctx context.Context, helper string) *web.Request {
	r, ok := viewrequest.From(ctx).(*web.Request)
	if !ok {
		panic(fmt.Sprintf("view: %s needs the request, but the component isn't rendering for one: render it with web.View, or view.Render with the request, and leave it out of mail views", helper))
	}

	return r
}

// VendorAsset returns the URL of a file that a package serves, such as its
// stylesheet, with a hash of the file so browsers fetch it again only when
// it changes:
//
//	<link rel="stylesheet" href={ view.VendorAsset(ctx, "inspire", "inspire.css") }/>
//
// It works in any view whose ctx carries the application, including a mail
// view, with URLs rooted at the request's host in a request and at
// APP_URL elsewhere. A file that doesn't exist gets a URL without a hash.
func VendorAsset(ctx context.Context, namespace, name string) string {
	name = strings.TrimPrefix(name, "/")
	link := urls.To(ctx, "vendor/"+namespace+"/"+name)
	assets := scope.Get[interface {
		AssetHash(namespace, name string) (string, bool)
	}](ctx, "view.VendorAsset")
	if id, ok := assets.AssetHash(namespace, name); ok {
		link += "?id=" + id
	}

	return link
}

// Render renders a view and returns its HTML, such as to save a copy of a
// report. In a handler, pass r, and the view's helpers read the request.
// With another context, such as a job's, the view renders as a mail view
// does: urls.Route and config.From work, and the helpers that read the
// request panic.
func Render(ctx context.Context, c templ.Component) ([]byte, error) {
	if r, ok := ctx.(*web.Request); ok {
		ctx = viewrequest.With(r.Context(), r)
	}

	var html bytes.Buffer
	if err := c.Render(ctx, &html); err != nil {
		return nil, err
	}

	return html.Bytes(), nil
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
// validation, or else the fallback, such as the value a model holds:
//
//	<input name="pages" value={ view.Old(ctx, "pages", book.Pages) }/>
//
// A field the user emptied stays empty rather than showing the fallback. The
// fallback is displayed as fmt.Sprint shows it, and a nil pointer shows
// nothing. Name a nested field with dots, as in address.city. Password
// fields are never kept.
func Old(ctx context.Context, field string, fallback ...any) string {
	if value, ok := oldInput(ctx, "Old", field); ok {
		return display(value)
	}
	if len(fallback) > 0 {
		return display(fallback[0])
	}

	return ""
}

// Selected reports whether an option's value is the field's choice: what the
// user submitted before a failed validation, or else current, such as the
// value a model holds. Use it for an <option>'s selected attribute:
//
//	<option value={ strconv.Itoa(rating) } selected?={ view.Selected(ctx, "rating", rating, book.Rating) }>{ rating }</option>
//
// Values match when they display the same, so the number 3 matches the
// submitted text "3". When the choice is a list, such as a multiple select's,
// any of its items may match.
func Selected(ctx context.Context, field string, value, current any) bool {
	return chosen(ctx, "Selected", field, value, current)
}

// Checked reports whether a checkbox or radio button is checked, as Selected
// does for an option. For a single checkbox, current may be a bool:
//
//	<input type="hidden" name="published" value="0"/>
//	<input type="checkbox" name="published" value="1" checked?={ view.Checked(ctx, "published", 1, post.Published) }/>
//
// A browser sends nothing for an unchecked box, so put a hidden field with
// the same name before it, as above, to keep it unchecked after a failed
// submission.
func Checked(ctx context.Context, field string, value, current any) bool {
	return chosen(ctx, "Checked", field, value, current)
}

// chosen reports whether value is the field's old input, or else current.
func chosen(ctx context.Context, helper, field string, value, current any) bool {
	choice, ok := oldInput(ctx, helper, field)
	if !ok {
		if checked, isBool := current.(bool); isBool {
			return checked
		}
		choice = current
	}

	want := display(value)
	if items := reflect.ValueOf(choice); items.Kind() == reflect.Slice && items.Type().Elem().Kind() != reflect.Uint8 {
		for i := range items.Len() {
			if display(items.Index(i).Interface()) == want {
				return true
			}
		}

		return false
	}

	return display(choice) == want
}

// oldInput returns the field's old input, and whether the previous request
// flashed the field.
func oldInput(ctx context.Context, helper, field string) (any, bool) {
	r := request(ctx, helper)
	if !r.HasSession() {
		return nil, false
	}

	return r.Session().OldInput(field)
}

// display returns a value as a form shows it: text as it is, nil and a nil
// pointer as "", a pointer as what it points to, and anything else as
// fmt.Sprint formats it.
func display(value any) string {
	switch value := value.(type) {
	case nil:
		return ""
	case string:
		return value
	}
	if v := reflect.ValueOf(value); v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return ""
		}

		return display(v.Elem().Interface())
	}

	return fmt.Sprint(value)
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
// the one named, in the order the form declares its fields. They're the
// errors the session flashed, or those a response gave the view with
// web.Response.WithErrors.
func Errors(ctx context.Context, bag ...string) validation.Errors {
	r := request(ctx, "Errors")
	name := session.DefaultBag
	if len(bag) > 0 {
		name = cmp.Or(bag[0], session.DefaultBag)
	}

	if fields, ok := viewrequest.Errors(ctx, name); ok {
		return fields
	}
	if !r.HasSession() {
		return nil
	}

	return r.Session().Errors(name)
}

// Session returns the session's value at key as a T, such as a flashed
// status message. It reports false when the key is missing, its value isn't
// a T, or the route has no session:
//
//	if status, ok := view.Session[string](ctx, "status"); ok {
//		<div class="alert">{ status }</div>
//	}
func Session[T any](ctx context.Context, key string) (T, bool) {
	r := request(ctx, "Session")
	if !r.HasSession() {
		var zero T
		return zero, false
	}

	return session.Value[T](r.Session(), key)
}

// Head renders the page's head metadata: its title, description,
// canonical link, and social tags. They come from the application's head
// defaults, the route, what handlers merged with head.Merge, and then the
// heads given here, such as a title that the layout takes:
//
//	templ Layout(title string) {
//		<head>
//			<meta charset="utf-8"/>
//			@view.Head(head.Head{Title: title})
//		</head>
//	}
//
// The render fails when a title template doesn't hold %s once.
func Head(above ...head.Head) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		request(ctx, "Head")
		tags, err := head.Render(ctx, above...)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, tags)

		return err
	})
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
		assets := vite.From(ctx)
		tags, err := assets.Tags(entries...)
		html := string(tags)
		if errors.Is(err, vite.ErrNoManifest) {
			slog.WarnContext(ctx, "Vite has no build, so pages load no assets: run npm run build, or npm run dev", "error", err)
			html = "<!-- Vite manifest not found -->"
		} else if err != nil {
			return err
		}

		if _, hot := assets.HotURL(); hot && config.From(ctx).App.Debug {
			html += reload.Script(config.From(ctx).App.BasePath)
		}
		_, err = io.WriteString(w, html)

		return err
	})
}

// ViteAsset returns the URL of a file that your Vite build processed, such
// as an image, by its path in your application:
//
//	<img src={ view.ViteAsset(ctx, "resources/images/logo.png") } alt="Laravel"/>
//
// List the files in the assets option of laravel-vite-plugin. ViteAsset
// returns an error, which fails the view, when the build doesn't have the
// file. Without a build, it returns an empty URL and logs a warning, so
// pages still render, as in tests. It works in any view whose ctx carries
// the application.
func ViteAsset(ctx context.Context, path string) (string, error) {
	url, err := vite.From(ctx).Asset(path)
	if errors.Is(err, vite.ErrNoManifest) {
		slog.WarnContext(ctx, "Vite has no build, so the asset has no URL: run npm run build, or npm run dev", "asset", path, "error", err)

		return "", nil
	}

	return url, err
}

// ViteReactRefresh renders React Fast Refresh's preamble while Vite's
// development server runs, and nothing otherwise. Place it before Vite.
func ViteReactRefresh() templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		_, err := io.WriteString(w, string(vite.From(ctx).ReactRefresh()))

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
