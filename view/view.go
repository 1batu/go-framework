// Package view renders views, which are html/template files in
// resources/views, and holds the functions that Laravel gives every view.
// Each function reads what it needs, such as the request, from the context
// of the render, so a view calls it without passing anything along:
//
//	<form method="POST" action="{{route "posts.update" "post" .Post.ID}}">
//		{{csrfField}}
//		{{methodField "PUT"}}
//		<input name="title" value="{{old "title" .Post.Title}}">
//		{{with error "title"}}<p class="error">{{.}}</p>{{end}}
//	</form>
//
// The functions that read the request, such as csrfField and old, work in
// views that web.View renders, and that Render renders with a request. A
// mail view, or a view that a job renders, has no request, so they fail in
// it. vite, viteAsset, and vendorAsset need only the application, so they
// work in any view. Any view may build URLs with route and url, and read
// the configuration with config.
//
// Every view may also format values and work with lists. Functions that
// take options take the value last, so a pipeline can pass it:
//
//	<h2>{{.Title | title}}</h2>
//	<time>{{date "Jan 2, 15:04" .PublishedAt}}</time> · {{forHumans .CreatedAt}}
//	<footer>© {{date "2006" now}}</footer>
//	<p>{{.Tags | join ", "}}</p>
//	<p>{{.Summary | default "No summary yet."}}</p>
//	<p>Total: {{sum "Total" .Orders | round 2}}</p>
//	{{range groupBy "Status" .Orders}}<h3>{{.Key}}</h3>{{len .Items}}{{end}}
//	{{dump .}}
package view

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/date"
	"github.com/laravel/go-framework/head"
	"github.com/laravel/go-framework/internal/reload"
	"github.com/laravel/go-framework/internal/scope"
	"github.com/laravel/go-framework/internal/viewrequest"
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/str"
	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/vite"
	"github.com/laravel/go-framework/web"
)

// Render renders the view named name with data and returns its HTML, such
// as to save a copy of a report. In a handler, pass r, and the view's
// functions read the request. With another context, such as a job's, the
// view renders as a mail view does: route and config work, and the
// functions that read the request fail.
func Render(ctx context.Context, name string, data any) ([]byte, error) {
	views := scope.Get[interface{ Views() web.Views }](ctx, "view.Render").Views()
	if r, ok := ctx.(*web.Request); ok {
		ctx = viewrequest.With(r.Context(), r)
	}

	var html bytes.Buffer
	if err := views.Render(ctx, &html, name, data); err != nil {
		return nil, err
	}

	return html.Bytes(), nil
}

// Funcs returns the functions Laravel gives every view, bound to ctx, the
// context of the render. The application calls it for each set of views it
// parses.
func Funcs(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"config": func() *config.Config { return config.From(ctx) },
		"route": func(name string, params ...any) (string, error) {
			return urls.Route(ctx, name, params...)
		},
		"url":         func(path string) string { return urls.To(ctx, path) },
		"vendorAsset": func(namespace, name string) string { return VendorAsset(ctx, namespace, name) },
		"vite":        func(entries ...string) (template.HTML, error) { return viteTags(ctx, entries) },
		"viteAsset":   func(path string) (string, error) { return viteAsset(ctx, path) },
		"viteReactRefresh": func() template.HTML {
			return vite.From(ctx).ReactRefresh(ctx)
		},
		"cspNonce":    func() string { return vite.CSPNonce(ctx) },
		"head":        func(title ...string) (template.HTML, error) { return headTags(ctx, title) },
		"csrfToken":   func() string { return csrfToken(ctx, "csrfToken") },
		"csrfField":   func() template.HTML { return csrfField(ctx) },
		"methodField": methodField,
		"old":         func(field string, fallback ...any) string { return old(ctx, field, fallback...) },
		"selected": func(field string, value, current any) bool {
			return chosen(ctx, "selected", field, value, current)
		},
		"checked": func(field string, value, current any) bool {
			return chosen(ctx, "checked", field, value, current)
		},
		"error":   func(field string, bag ...string) string { return firstError(ctx, field, bag...) },
		"errors":  func(bag ...string) validation.Errors { return fieldErrors(ctx, bag...) },
		"session": func(key string) any { return sessionValue(ctx, key) },
		"shared":  func(key string) any { return shared(ctx)[key] },
		"auth":    func() bool { return loggedIn(ctx, "auth") },
		"guest":   func() bool { return !loggedIn(ctx, "guest") },
		"user":    func() any { return user(ctx) },
		"can":     func(ability any) (bool, error) { return can(ctx, "can", ability) },
		"cannot": func(ability any) (bool, error) {
			allowed, err := can(ctx, "cannot", ability)
			return !allowed, err
		},
		"pageLinks": pageLinks,
		"isText":    func() bool { return mail.IsText(ctx) },
		"mso":       mso,
		"json":      toJSON,
		"merge":     merge,

		"upper":     caseOf(strings.ToUpper),
		"lower":     caseOf(strings.ToLower),
		"title":     caseOf(str.Title),
		"date":      func(args ...any) (string, error) { return formatDate(args) },
		"forHumans": func(t any) (string, error) { return forHumans(ctx, t) },
		"now":       func() time.Time { return date.Now(ctx) },
		"default":   fallback,
		"round":     round,
		"dump":      func(value any) template.HTML { return dump(ctx, value) },

		"list":    func(items ...any) []any { return items },
		"join":    join,
		"first":   first,
		"last":    last,
		"sort":    sortList,
		"reverse": reverse,
		"unique":  unique,
		"pluck":   pluck,
		"groupBy": groupBy,
		"batch":   batch,
		"sum":     sum,
		"min":     func(args ...any) (any, error) { return extreme(-1, args) },
		"max":     func(args ...any) (any, error) { return extreme(1, args) },
		"seq":     seq,
	}
}

type sharedKey struct{}

// Share returns a copy of r whose views may read value under key with
// shared, such as the team the user works in, which a layout shows. A
// middleware shares the value and passes the copy on:
//
//	return next(view.Share(r, "team", team))
//
// A view reads it as {{with shared "team"}}{{.Name}}{{end}}. shared returns
// nil for a key the request didn't share.
func Share(r *web.Request, key string, value any) *web.Request {
	values := maps.Clone(shared(r))
	if values == nil {
		values = map[string]any{}
	}
	values[key] = value

	return r.WithContext(context.WithValue(r.Context(), sharedKey{}, values))
}

func shared(ctx context.Context) map[string]any {
	values, _ := ctx.Value(sharedKey{}).(map[string]any)

	return values
}

// Exists reports whether there's a view named name, such as to render a
// page of its own for some records and a default for the others:
//
//	name := "plans." + plan.Slug
//	if !view.Exists(r, name) {
//		name = "plans.default"
//	}
func Exists(ctx context.Context, name string) bool {
	return scope.Get[interface{ Views() web.Views }](ctx, "view.Exists").Views().Has(name)
}

// request returns the request ctx renders a view for.
func request(ctx context.Context, helper string) *web.Request {
	r, ok := viewrequest.From(ctx).(*web.Request)
	if !ok {
		panic(fmt.Sprintf("view: %s needs the request, but the view isn't rendering for one: render it with web.View, or view.Render with the request, and leave it out of mail views", helper))
	}

	return r
}

// VendorAsset returns the URL of a file that a package serves, such as its
// stylesheet, with a hash of the file so browsers fetch it again only when
// it changes, as a view's vendorAsset does:
//
//	link := view.VendorAsset(r, "inspire", "inspire.css")
//
// URLs are rooted at the request's host in a request and at APP_URL
// elsewhere. A file that doesn't exist gets a URL without a hash.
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

// csrfToken returns the session's CSRF token. It's empty on a route without
// a session.
func csrfToken(ctx context.Context, helper string) string {
	r := request(ctx, helper)
	if !r.HasSession() {
		return ""
	}

	return r.Session().Token()
}

// csrfField renders the hidden _token field that a form posting to the
// application needs, or nothing on a route without a session.
func csrfField(ctx context.Context) template.HTML {
	token := csrfToken(ctx, "csrfField")
	if token == "" {
		return ""
	}

	return template.HTML(`<input type="hidden" name="_token" value="` + template.HTMLEscapeString(token) + `" autocomplete="off">`)
}

// methodField renders the hidden _method field that makes a form's POST
// act as another method, such as PUT or DELETE.
func methodField(method string) template.HTML {
	return template.HTML(`<input type="hidden" name="_method" value="` + template.HTMLEscapeString(method) + `">`)
}

// old returns the value the user submitted for a field before a failed
// validation, or else the fallback. A field the user emptied stays empty.
func old(ctx context.Context, field string, fallback ...any) string {
	if value, ok := oldInput(ctx, "old", field); ok {
		return display(value)
	}
	if len(fallback) > 0 {
		return display(fallback[0])
	}

	return ""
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

// firstError returns a field's first validation error, or "".
func firstError(ctx context.Context, field string, bag ...string) string {
	if messages := fieldErrors(ctx, bag...).Messages(field); len(messages) > 0 {
		return messages[0]
	}

	return ""
}

// fieldErrors returns every field's validation errors, from the default
// bag or the one named, in the order the form declares its fields.
func fieldErrors(ctx context.Context, bag ...string) validation.Errors {
	r := request(ctx, "errors")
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

// sessionValue returns the session's value at key, or nil.
func sessionValue(ctx context.Context, key string) any {
	r := request(ctx, "session")
	if !r.HasSession() {
		return nil
	}
	value, _ := session.Value[any](r.Session(), key)

	return value
}

// headTags renders the page's head metadata, with title over what the
// routes and handlers merged.
func headTags(ctx context.Context, title []string) (template.HTML, error) {
	request(ctx, "head")
	var above []head.Head
	if len(title) > 0 {
		above = append(above, head.Head{Title: title[0]})
	}
	tags, err := head.Render(ctx, above...)

	return template.HTML(tags), err
}

// logger returns the logger of ctx's application, which logs to the test in
// a test, or the default logger outside an application.
func logger(ctx context.Context) *slog.Logger {
	if app, ok := scope.Find[interface{ Logger() *slog.Logger }](ctx); ok {
		return app.Logger()
	}

	return slog.Default()
}

// viteTags renders the tags that load Vite entry points. Without a build, it
// renders a comment and logs a warning, so pages still render, as in tests.
// While the development server runs in debug mode, the page also reloads
// when the application restarts or a view changes.
func viteTags(ctx context.Context, entries []string) (template.HTML, error) {
	assets := vite.From(ctx)
	tags, err := assets.Tags(ctx, entries...)
	if errors.Is(err, vite.ErrNoManifest) {
		logger(ctx).WarnContext(ctx, "Vite has no build, so pages load no assets: run npm run build, or npm run dev", "error", err)
		tags = "<!-- Vite manifest not found -->"
	} else if err != nil {
		return "", err
	}

	if _, hot := assets.HotURL(); hot && config.From(ctx).App.Debug {
		tags += template.HTML(reload.Script(config.From(ctx).App.BasePath, vite.CSPNonce(ctx)))
	}

	return tags, nil
}

// viteAsset returns the URL of a file that the Vite build processed. Without
// a build, it returns an empty URL and logs a warning.
func viteAsset(ctx context.Context, path string) (string, error) {
	url, err := vite.From(ctx).Asset(path)
	if errors.Is(err, vite.ErrNoManifest) {
		logger(ctx).WarnContext(ctx, "Vite has no build, so the asset has no URL: run npm run build, or npm run dev", "asset", path, "error", err)

		return "", nil
	}

	return url, err
}

// mso wraps markup for Outlook on Windows in a conditional comment, which
// other mail clients skip. html/template drops the comments a view writes,
// so a view writes them with mso instead. The markup is written as it is,
// so give it only the view's own text, never data.
func mso(markup string) template.HTML {
	return template.HTML("<!--[if mso]>" + markup + "<![endif]-->")
}

// toJSON encodes value as JSON, for an attribute that a script reads, such
// as Alpine's x-data.
func toJSON(value any) (string, error) {
	encoded, err := json.Marshal(value)

	return string(encoded), err
}

// merge renders a component's attributes with its defaults: the class and
// style it's given add to the defaults, and any other attribute replaces
// its default. A true value renders the attribute's bare name, as in
// disabled, and false leaves it out. Values are escaped.
func merge(attrs, defaults map[string]any) template.HTMLAttr {
	merged := maps.Clone(defaults)
	if merged == nil {
		merged = map[string]any{}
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

	var rendered []string
	for _, name := range slices.Sorted(maps.Keys(merged)) {
		switch value := merged[name].(type) {
		case bool:
			if value {
				rendered = append(rendered, template.HTMLEscapeString(name))
			}
		default:
			rendered = append(rendered, template.HTMLEscapeString(name)+`="`+template.HTMLEscapeString(fmt.Sprint(value))+`"`)
		}
	}

	return template.HTMLAttr(strings.Join(rendered, " "))
}
