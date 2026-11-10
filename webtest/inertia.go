package webtest

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"

	"github.com/google/go-cmp/cmp"

	"github.com/laravel/go-framework/internal/dot"
)

// An inertiaPage is the page object an Inertia response carries.
type inertiaPage struct {
	Component     string              `json:"component"`
	Props         map[string]any      `json:"props"`
	URL           string              `json:"url"`
	Version       string              `json:"version"`
	DeferredProps map[string][]string `json:"deferredProps"`
}

const pageScript = `<script data-page="app" type="application/json">`

// page returns the Inertia page the response carries: the JSON body of an
// Inertia visit, or the page in a full visit's HTML.
func (res *Response) page() (*inertiaPage, bool) {
	res.t.Helper()

	body := res.Body
	if res.Header.Get("X-Inertia") == "" {
		start := strings.Index(body, pageScript)
		end := strings.Index(body[max(start, 0):], "</script>")
		if start < 0 || end < 0 {
			res.t.Errorf("the response isn't an Inertia page\nbody: %s", excerpt(res.Body))
			return nil, false
		}
		body = body[start+len(pageScript) : start+end]
	}

	var page inertiaPage
	if err := json.Unmarshal([]byte(body), &page); err != nil {
		res.t.Errorf("the response's Inertia page isn't valid JSON: %v\nbody: %s", err, excerpt(res.Body))
		return nil, false
	}

	return &page, true
}

// AssertInertia checks that the response is an Inertia page of the
// component, such as Users/Show.
func (res *Response) AssertInertia(component string) *Response {
	res.t.Helper()

	if page, ok := res.page(); ok && page.Component != component {
		res.t.Errorf("the Inertia page is %q, want %q", page.Component, component)
	}

	return res
}

// AssertProp checks the Inertia page's prop at a dot path, such as
// user.name. want may be any value that encodes to JSON.
func (res *Response) AssertProp(path string, want any) *Response {
	res.t.Helper()

	page, ok := res.page()
	if !ok {
		return res
	}

	got, found := dot.Get(page.Props, path)
	if !found {
		res.t.Errorf("the Inertia page has no prop %q; its props are %v", path, page.Props)
		return res
	}
	if diff := cmp.Diff(normalize(res.t, want), got); diff != "" {
		res.t.Errorf("Inertia prop %q differs (-want +got):\n%s", path, diff)
	}

	return res
}

// AssertPropMissing checks that the Inertia page has no prop at a dot path,
// as for a deferred prop on the first visit.
func (res *Response) AssertPropMissing(path string) *Response {
	res.t.Helper()

	if page, ok := res.page(); ok {
		if got, found := dot.Get(page.Props, path); found {
			res.t.Errorf("the Inertia page has %v at %q, want nothing", got, path)
		}
	}

	return res
}

// AssertDeferred checks that the Inertia page loads each prop after it
// renders, as [inertia.Defer] makes it.
func (res *Response) AssertDeferred(props ...string) *Response {
	res.t.Helper()

	page, ok := res.page()
	if !ok {
		return res
	}

	for _, prop := range props {
		deferred := false
		for _, group := range page.DeferredProps {
			deferred = deferred || slices.Contains(group, prop)
		}
		if !deferred {
			res.t.Errorf("the Inertia page doesn't defer %q; it defers %v", prop, page.DeferredProps)
		}
	}

	return res
}

// ReloadOnly sends the partial reload that asks the response's Inertia
// page for some of its props, as the client does to load deferred props or
// to refresh a list:
//
//	client.Get("/users/1").AssertDeferred("activity").
//		ReloadOnly("activity").AssertProp("activity.0.title", "Signed in")
func (res *Response) ReloadOnly(props ...string) *Response {
	res.t.Helper()

	return res.reload("X-Inertia-Partial-Data", props)
}

// ReloadExcept sends the partial reload that asks the response's Inertia
// page for every prop but some.
func (res *Response) ReloadExcept(props ...string) *Response {
	res.t.Helper()

	return res.reload("X-Inertia-Partial-Except", props)
}

func (res *Response) reload(header string, props []string) *Response {
	res.t.Helper()

	page, ok := res.page()
	if !ok {
		res.t.FailNow()
	}

	request := httptest.NewRequest(http.MethodGet, page.URL, nil)
	request.Header.Set("X-Inertia", "true")
	request.Header.Set("X-Inertia-Version", page.Version)
	request.Header.Set("X-Inertia-Partial-Component", page.Component)
	request.Header.Set(header, strings.Join(props, ","))

	return res.client.Do(request)
}
