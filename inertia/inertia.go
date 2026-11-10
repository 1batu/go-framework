// Package inertia renders Inertia pages: a handler returns a page component
// and its props, and Inertia's client renders them with React, Vue, or
// Svelte, with no API in between.
//
//	func Show(r *web.Request) *web.Response {
//		user, err := store.FindUser(r.Context(), r.PathValue("user"))
//		if err != nil {
//			return web.Fail(err)
//		}
//
//		return inertia.Render("Users/Show", inertia.Props{"user": user})
//	}
//
// Pages need the [Middleware] on their routes. The package implements the
// server side of the Inertia v3 protocol.
package inertia

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"html/template"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/web"
)

// Session keys, the same as Inertia's Laravel adapter uses.
const (
	flashKey        = "inertia.flash_data"
	clearHistoryKey = "inertia.clear_history"
)

// Middleware serves Inertia pages on the routes it runs on. Add it to the
// web middleware group:
//
//	m.Web.Append(inertia.Middleware{Share: shared, ErrorPage: "Error"})
//
// Every field is optional.
type Middleware struct {
	// RootView is the view that holds a full page visit's HTML. Empty means
	// app, resources/views/app.html.
	RootView string
	// Share returns the props every page receives, such as the signed-in
	// user. It runs before the handler.
	Share func(r *web.Request) (Props, error)
	// Version returns the asset version. When it changes, the client loads
	// the next page in full, to pick up the new assets. Nil means a hash of
	// the Vite build's manifest.
	Version func(r *web.Request) string
	// ErrorPage is the page component that renders error responses, such
	// as Error. It receives status and message props. Empty means errors
	// render as they do on other routes.
	ErrorPage string
	// EncryptHistory encrypts every page's state in the browser's history.
	EncryptHistory bool
}

type contextKey struct{}

// state is what the middleware shares with the pages of one request.
type state struct {
	m       Middleware
	shared  Props
	version string
	encrypt bool
	flashed map[string]any
}

func from(r *web.Request) (*state, error) {
	st, ok := r.Context().Value(contextKey{}).(*state)
	if !ok {
		return nil, fmt.Errorf("inertia: %s %s has no Inertia: add inertia.Middleware to its route's middleware", r.Method, r.URL.Path)
	}

	return st, nil
}

// Handle shares the middleware's props and settings with the request's
// pages, and adapts the response to Inertia's protocol.
func (m Middleware) Handle(r *web.Request, next web.Next) *web.Response {
	st := &state{m: m, version: m.version(r), encrypt: m.EncryptHistory}

	shared := Props{"errors": Always(validationErrors(r))}
	if m.Share != nil {
		props, err := m.Share(r)
		if err != nil {
			return web.Fail(err)
		}
		maps.Copy(shared, props)
	}
	st.shared = shared

	r = r.WithContext(context.WithValue(r.Context(), contextKey{}, st))
	res := next(r)
	res = m.errorPage(r, res)
	vary(res)
	if isRedirect(res.Status) && r.HasSession() {
		// Flash data the visitor hasn't seen yet survives another redirect.
		if flashed, ok := session.Value[map[string]any](r.Session(), flashKey); ok {
			r.Session().Flash(flashKey, flashed)
		}
	}

	if r.Header.Get(headerInertia) == "" {
		return res
	}

	if r.Method == http.MethodGet && r.Header.Get(headerVersion) != st.version {
		return st.versionChanged(r)
	}
	if res.Status == http.StatusFound && slices.Contains([]string{http.MethodPut, http.MethodPatch, http.MethodDelete, "QUERY"}, r.Method) {
		res.Status = http.StatusSeeOther
	}
	if location := res.Header.Get("Location"); isRedirect(res.Status) && strings.Contains(location, "#") && !r.IsPrefetch() {
		redirect := web.NoContent().WithStatus(http.StatusConflict).WithHeader(headerRedirect, location)
		for _, cookie := range res.Cookies() {
			redirect.WithCookie(cookie)
		}
		return redirect
	}

	return res
}

func (m Middleware) version(r *web.Request) string {
	if m.Version != nil {
		return m.Version(r)
	}

	hash, _ := r.Vite().ManifestHash()

	return hash
}

// versionChanged sends the client to load the page in full, which picks up
// the new assets. The session keeps its flash data for that visit.
func (st *state) versionChanged(r *web.Request) *web.Response {
	if r.HasSession() {
		r.Session().Reflash()
		if st.flashed != nil {
			r.Session().Flash(flashKey, st.flashed)
		}
	}

	return web.NoContent().WithStatus(http.StatusConflict).
		WithHeader(headerLocation, r.FullURL()).
		WithHeader(headerVersion, st.version)
}

// errorPage renders an error response as the error page component.
func (m Middleware) errorPage(r *web.Request, res *web.Response) *web.Response {
	cause := res.Cause()
	switch {
	case m.ErrorPage == "", cause == nil, res.Status < 400, r.ExpectsJSON():
		return res
	case res.Status >= 500 && r.Config().App.Debug:
		return res
	}

	// Outer middleware finish responses with a request that has no Inertia
	// state, so the page renders here.
	page := web.HTML("").WithStatus(res.Status)
	props := Props{"status": res.Status, "message": web.PublicMessage(r, cause)}
	if err := render(r, page, m.ErrorPage, props); err != nil {
		r.Report(err)
		return res
	}
	for key, values := range res.Header {
		if key != "Content-Type" && key != "Content-Length" {
			page.Header[key] = values
		}
	}

	return page
}

func vary(res *web.Response) {
	for _, value := range res.Header.Values("Vary") {
		for name := range strings.SplitSeq(value, ",") {
			if strings.EqualFold(strings.TrimSpace(name), headerInertia) {
				return
			}
		}
	}
	res.Header.Add("Vary", headerInertia)
}

func isRedirect(status int) bool {
	return status >= 300 && status < 400
}

// validationErrors returns the errors the previous request flashed, one
// message for each field, as Inertia's form helpers read them.
func validationErrors(r *web.Request) Func {
	return func(context.Context) (any, error) {
		errors := map[string]any{}
		if !r.HasSession() {
			return errors, nil
		}

		bags := map[string]map[string]string{}
		for name, fields := range r.Session().ErrorBags() {
			bag := map[string]string{}
			for field, messages := range fields {
				if len(messages) > 0 {
					bag[field] = messages[0]
				}
			}
			bags[name] = bag
		}

		def, ok := bags[session.DefaultBag]
		switch requested := r.Header.Get(headerErrorBag); {
		case ok && requested != "":
			errors[requested] = def
		case ok:
			for field, message := range def {
				errors[field] = message
			}
		default:
			for name, bag := range bags {
				errors[name] = bag
			}
		}

		return errors, nil
	}
}

// page is the page object the client renders.
type page struct {
	Component      string         `json:"component"`
	Props          map[string]any `json:"props"`
	URL            string         `json:"url"`
	Version        string         `json:"version"`
	metadata       `json:",inline"`
	ClearHistory   bool           `json:"clearHistory,omitzero"`
	EncryptHistory bool           `json:"encryptHistory,omitzero"`
	Flash          map[string]any `json:"flash,omitempty"`
}

// Render returns the response for a page component, such as Users/Show,
// which is resources/js/pages/Users/Show.tsx, with its props.
//
// A full visit receives the root view with the page in it, and an Inertia
// visit receives the page as JSON. The props resolve right after the
// handler returns, and a partial reload runs only the [Func] props it asks
// for. A route without the [Middleware] makes the response a 500.
func Render(component string, props Props) *web.Response {
	return web.HTML("").Then(func(r *web.Request, res *web.Response) error {
		return render(r, res, component, props)
	})
}

func render(r *web.Request, res *web.Response, component string, props Props) error {
	st, err := from(r)
	if err != nil {
		return err
	}

	p, err := st.page(r, component, props)
	if err != nil {
		return err
	}

	if r.Header.Get(headerInertia) != "" {
		body, err := json.Marshal(p, json.Deterministic(true))
		if err != nil {
			return fmt.Errorf("inertia: encoding the props of %s: %w", component, err)
		}
		res.Body = body
		res.Header.Set("Content-Type", "application/json")
		res.Header.Set(headerInertia, "true")

		return nil
	}

	res.Body, err = st.rootView(r, p)

	return err
}

func (st *state) page(r *web.Request, component string, props Props) (*page, error) {
	rs := newResolver(r, component)
	resolved, err := rs.resolve(r.Context(), st.shared, props)
	if err != nil {
		return nil, err
	}

	p := &page{
		Component:      component,
		Props:          resolved,
		URL:            cmp.Or(r.RequestURI, r.URL.RequestURI()),
		Version:        st.version,
		metadata:       rs.meta,
		EncryptHistory: st.encrypt,
	}
	if r.HasSession() {
		s := r.Session()
		if s.Pull(clearHistoryKey) != nil {
			p.ClearHistory = true
		}
		if flashed, ok := session.Value[map[string]any](s, flashKey); ok && len(flashed) > 0 {
			s.Forget(flashKey)
			p.Flash, st.flashed = flashed, flashed
		}
	}

	return p, nil
}

// rootView renders the root view, with the page in its inertia and
// inertiaHead fields.
func (st *state) rootView(r *web.Request, p *page) ([]byte, error) {
	encoded, err := json.Marshal(p, json.Deterministic(true), jsontext.EscapeForHTML(true))
	if err != nil {
		return nil, fmt.Errorf("inertia: encoding the props of %s: %w", p.Component, err)
	}

	body := template.HTML(`<script data-page="app" type="application/json">` + string(encoded) + `</script><div id="app"></div>`)
	var head template.HTML
	if rendered, ok := serverRender(r, encoded); ok {
		body, head = rendered.body, rendered.head
	}

	var data map[string]any
	if err := json.Unmarshal(encoded, &data); err != nil {
		return nil, err
	}

	return r.RenderView(cmp.Or(st.m.RootView, "app"), map[string]any{
		"page":        data,
		"inertia":     body,
		"inertiaHead": head,
	})
}

// Location returns a response that makes the browser load url in full,
// for a page outside the application, such as a payment page. A request
// that isn't an Inertia visit is redirected.
func Location(url string) *web.Response {
	return web.HTML("").Then(func(r *web.Request, res *web.Response) error {
		res.Body = nil
		if r.Header.Get(headerInertia) != "" {
			res.Status = http.StatusConflict
			res.Header.Set(headerLocation, url)
		} else {
			res.Status = http.StatusFound
			res.Header.Set("Location", url)
		}
		res.Header.Del("Content-Type")

		return nil
	})
}

// Flash flashes data to the next page the visitor sees, in its flash field
// rather than its props, such as a toast after a form saves. It needs the
// route to have a session.
func Flash(r *web.Request, key string, value any) {
	s := r.Session()
	flashed, _ := session.Value[map[string]any](s, flashKey)
	if flashed == nil {
		flashed = map[string]any{}
	}
	flashed[key] = value

	s.Flash(flashKey, flashed)
}

// EncryptHistory encrypts the state of the page this request renders in
// the browser's history. It panics on a route without the [Middleware].
func EncryptHistory(r *web.Request) {
	st, err := from(r)
	if err != nil {
		panic(err)
	}
	st.encrypt = true
}

// ClearHistory makes the next page the visitor sees discard the encrypted
// history, such as after they log out. It needs the route to have a
// session.
func ClearHistory(r *web.Request) {
	r.Session().Flash(clearHistoryKey, true)
}

// ssrResponse is what the server-side rendering server returns.
type ssrResponse struct {
	head template.HTML
	body template.HTML
}

// serverRender renders the page with the SSR server, when INERTIA_SSR is
// on. A server that is down or fails leaves the page to the client.
func serverRender(r *web.Request, encoded []byte) (ssrResponse, bool) {
	cfg := r.Config().Inertia
	if !cfg.SSR {
		return ssrResponse{}, false
	}

	url := cfg.SSRURL + "/render"
	if hot, ok := r.Vite().HotURL(); ok {
		url = hot + "/__inertia_ssr"
	}

	request, err := http.NewRequestWithContext(r.Context(), http.MethodPost, url, bytes.NewReader(encoded))
	if err != nil {
		return ssrResponse{}, false
	}
	request.Header.Set("Content-Type", "application/json")

	reply, err := http.DefaultClient.Do(request)
	if err == nil && reply.StatusCode != http.StatusOK {
		err = fmt.Errorf("the server answered %s", reply.Status)
	}
	var rendered struct {
		Head []string `json:"head"`
		Body string   `json:"body"`
	}
	if err == nil {
		err = json.UnmarshalRead(reply.Body, &rendered)
	}
	if reply != nil {
		reply.Body.Close()
	}
	if err != nil {
		r.Report(fmt.Errorf("inertia: server-side rendering at %s failed, so the page renders in the browser: %w", url, err))
		return ssrResponse{}, false
	}

	return ssrResponse{head: template.HTML(strings.Join(rendered.Head, "\n")), body: template.HTML(rendered.Body)}, true
}
