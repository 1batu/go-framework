package inertia

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/head"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/view"
	"github.com/laravel/go-framework/vite"
	"github.com/laravel/go-framework/web"
)

// Session keys, the same as Inertia's Laravel adapter uses.
const (
	flashKey            = "inertia.flash_data"
	clearHistoryKey     = "inertia.clear_history"
	preserveFragmentKey = "inertia.preserve_fragment"
)

// page is the page object the client renders.
type page struct {
	Component        string         `json:"component"`
	Props            map[string]any `json:"props"`
	URL              string         `json:"url"`
	Version          string         `json:"version"`
	metadata         `json:",inline"`
	ClearHistory     bool           `json:"clearHistory,omitzero"`
	EncryptHistory   bool           `json:"encryptHistory,omitzero"`
	PreserveFragment bool           `json:"preserveFragment,omitzero"`
	Flash            map[string]any `json:"flash,omitempty"`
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
	if err := guardHead("page", props); err != nil {
		return err
	}

	p, err := st.page(r, component, props)
	if err != nil {
		return err
	}

	// Escaping HTML lets the root view hold the page in a script element.
	encoded, err := json.Marshal(p, json.Deterministic(true), jsontext.EscapeForHTML(true))
	if err != nil {
		return fmt.Errorf("inertia: encoding the props of %s: %w", component, err)
	}

	if r.Header.Get(headerInertia) != "" {
		res.Body = encoded
		res.Header.Set("Content-Type", "application/json")
		res.Header.Set(headerInertia, "true")

		return nil
	}

	res.Body, err = st.rootView(r, component, encoded)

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
		if s.Pull(preserveFragmentKey) != nil {
			p.PreserveFragment = true
		}
		if flashed, ok := session.Value[map[string]any](s, flashKey); ok && len(flashed) > 0 {
			s.Forget(flashKey)
			p.Flash = flashed
		}
	}

	return p, nil
}

// A Root is what a root view renders around a page, as the data of
// resources/views/app.html:
//
//	<!DOCTYPE html>
//	<html lang="en">
//		<head>
//			{{vite "resources/js/app.tsx" (print "resources/js/pages/" .Component ".tsx")}}
//			{{.Head}}
//		</head>
//		<body>
//			{{.Body}}
//		</body>
//	</html>
type Root struct {
	// Component is the page component, such as Users/Show.
	Component string
	// Head is the page's head metadata, such as its title and description,
	// which handlers set with head.Merge. With server-side rendering, the
	// tags it returned that the metadata doesn't hold follow.
	Head template.HTML
	// Body is the element that Inertia's client renders the page in, with
	// the page's data.
	Body template.HTML
	// Data is the data that the handler passed to [ViewData], for this
	// response's root view only, such as {{.Data.theme}}. The page doesn't
	// receive it.
	Data map[string]any
}

// rootView renders the root view around the encoded page.
func (st *state) rootView(r *web.Request, component string, encoded []byte) ([]byte, error) {
	tags, err := head.Tags(r.Context())
	if err != nil {
		return nil, err
	}

	rendered, body, ok := serverRender(r, encoded)
	if !ok {
		body = `<script data-page="app" type="application/json">` + string(encoded) + `</script><div id="app"></div>`
	}
	tags = append(tags, foreign(tags, rendered)...)

	return view.Render(r, cmp.Or(st.view, "app"), Root{Component: component, Head: template.HTML(strings.Join(tags, "\n")), Body: template.HTML(body), Data: st.viewData})
}

// inertiaKey matches the data-inertia attribute in an element's opening tag.
var inertiaKey = regexp.MustCompile(`^<[^>]*?\sdata-inertia=["']([^"']*)["']`)

// foreign returns the head elements that server-side rendering returned
// whose data-inertia key none of the head's tags has. The rest render the
// head's metadata again, from the head prop.
func foreign(tags, rendered []string) []string {
	keys := map[string]bool{}
	for _, tag := range tags {
		if match := inertiaKey.FindStringSubmatch(tag); match != nil {
			keys[match[1]] = true
		}
	}

	var others []string
	for _, element := range rendered {
		if match := inertiaKey.FindStringSubmatch(element); match == nil || !keys[match[1]] {
			others = append(others, element)
		}
	}

	return others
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
// rather than its props, such as a toast after a form saves. The data
// lasts until a page shows it, even across another redirect, and it doesn't
// come back when the visitor returns to the page through their history. It
// needs the route to have a session.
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

// ViewData passes a value to the root view of the page this request
// renders, as the root's Data, and not to the page itself, such as a
// theme for the html element's class:
//
//	inertia.ViewData(r, "theme", "dark")
//
//	return inertia.Render("Dashboard", inertia.Props{})
//
// An Inertia visit receives no root view, so it ignores the data. It
// panics on a route without the [Middleware].
func ViewData(r *web.Request, key string, value any) {
	st, err := from(r)
	if err != nil {
		panic(err)
	}
	st.viewData[key] = value
}

// PreserveFragment makes the client carry the fragment of the URL the
// visitor asked for, such as #install, over to the URL that this request
// redirects to. A browser doesn't send the fragment, so only the client
// knows it. It needs the route to have a session.
func PreserveFragment(r *web.Request) {
	r.Session().Flash(preserveFragmentKey, true)
}

// ClearHistory makes the next page the visitor sees discard the encrypted
// history, such as after they log out. It needs the route to have a
// session.
func ClearHistory(r *web.Request) {
	r.Session().Flash(clearHistoryKey, true)
}

// serverRender renders the page with the SSR server, when INERTIA_SSR is
// on. A server that is down, slow, or fails leaves the page to the client.
func serverRender(r *web.Request, encoded []byte) (head []string, body string, ok bool) {
	cfg := config.From(r).Inertia
	if !cfg.SSR {
		return nil, "", false
	}

	url := cfg.SSRURL + "/render"
	if hot, ok := vite.From(r).HotURL(); ok {
		url = hot + "/__inertia_ssr"
	}

	rendered, err := postPage(r.Context(), url, encoded)
	if err != nil {
		r.Report(fmt.Errorf("inertia: server-side rendering at %s failed, so the page renders in the browser: %w", url, err))
		return nil, "", false
	}
	// Vite's development server answers null while it warms up.
	if rendered == nil {
		return nil, "", false
	}

	return rendered.Head, rendered.Body, true
}

// ssrPage is what the SSR server renders a page into.
type ssrPage struct {
	Head []string `json:"head"`
	Body string   `json:"body"`
}

// ssrTimeout is how long a page waits for the SSR server before it renders
// in the browser instead.
const ssrTimeout = 5 * time.Second

func postPage(ctx context.Context, url string, encoded []byte) (*ssrPage, error) {
	ctx, cancel := context.WithTimeout(ctx, ssrTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")

	reply, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answered %s", reply.Status)
	}

	var rendered *ssrPage
	err = json.UnmarshalRead(reply.Body, &rendered)

	return rendered, err
}
