package routing

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/web"
)

// Handler returns the handler that dispatches requests to the registered
// routes. It fails when routes can't work together, with every problem in
// one error: a path that doesn't parse, two routes that match the same
// requests, or a name used twice.
func (rt *Router) Handler() (web.Handler, error) {
	table := rt.table
	dispatcher := &dispatcher{static: table.static, anyHost: &host{mux: http.NewServeMux()}}
	names := map[string]*Route{}
	var problems []error

	for _, route := range table.routes {
		if err := dispatcher.add(route); err != nil {
			problems = append(problems, fmt.Errorf("%s: %s: %w", route.at, route, err))
			continue
		}

		if other, taken := names[route.name]; taken && route.name != "" {
			problems = append(problems, fmt.Errorf("%s: %s: the name %q already belongs to %s", route.at, route, route.name, other))
		}
		names[route.name] = route
	}

	for _, fallback := range table.fallbacks {
		if err := dispatcher.addFallback(fallback); err != nil {
			problems = append(problems, fmt.Errorf("%s: fallback: %w", fallback.at, err))
		}
	}
	// The longest prefix is the closest fallback, and one with a domain is
	// closer than one without.
	slices.SortStableFunc(dispatcher.fallbacks, func(a, b *fallback) int {
		if (a.domain == nil) != (b.domain == nil) {
			if a.domain == nil {
				return 1
			}
			return -1
		}

		return len(b.prefix) - len(a.prefix)
	})

	if len(problems) > 0 {
		return nil, fmt.Errorf("routing: %d of the routes can't be registered:\n%w", len(problems), errors.Join(problems...))
	}

	delete(names, "")
	table.names = names

	return dispatcher.dispatch, nil
}

// Lookup finds a route by name, for URL generation. It finds nothing until
// [Router.Handler] has been called.
func (rt *Router) Lookup(name string) (urls.Route, bool) {
	route, ok := rt.table.names[name]
	if !ok {
		return urls.Route{}, false
	}

	return urls.Route{URI: route.uri, Domain: route.domain}, true
}

// Routes returns the registered routes in the order they were registered.
func (rt *Router) Routes() []web.Route {
	routes := make([]web.Route, len(rt.table.routes))
	for i, route := range rt.table.routes {
		routes[i] = route.info()
	}

	return routes
}

// A dispatcher finds the route for a request.
type dispatcher struct {
	// hosts are the routes with a domain, in the order the domains were
	// first used.
	hosts     []*host
	anyHost   *host
	fallbacks []*fallback
	static    string
}

// A host is the routes of one domain.
type host struct {
	pattern string
	domain  *domain
	mux     *http.ServeMux
}

type fallback struct {
	domain  *domain
	prefix  string
	handler web.Handler
}

func (d *dispatcher) add(route *Route) error {
	if route.handler == nil {
		return errors.New("the handler is nil")
	}

	paths, params, err := expand(route.uri)
	if err != nil {
		return err
	}

	host, err := d.host(route.domain)
	if err != nil {
		return err
	}
	if host.domain != nil {
		for _, name := range host.domain.params() {
			if slices.Contains(params, name) {
				return fmt.Errorf("the parameter %q is in both the domain and the path", name)
			}
			params = append(params, name)
		}
	}

	if route.redirect != "" {
		if err := checkDestination(route.redirect, params); err != nil {
			return err
		}
	}

	// A pattern without a method answers them all.
	methods := route.methods
	if len(methods) == 0 {
		methods = []string{""}
	}

	matched := &match{route: route, handler: route.pipeline()}
	for _, path := range paths {
		for _, method := range methods {
			if err := register(host.mux, strings.TrimSpace(method+" "+path), matched); err != nil {
				return err
			}
		}
	}

	return nil
}

func (d *dispatcher) addFallback(route *Route) error {
	if route.handler == nil {
		return errors.New("the handler is nil")
	}

	var domain *domain
	if route.domain != "" {
		parsed, err := parseDomain(route.domain)
		if err != nil {
			return err
		}
		domain = parsed
	}

	d.fallbacks = append(d.fallbacks, &fallback{
		domain:  domain,
		prefix:  strings.TrimSuffix(route.uri, "/"),
		handler: route.pipeline(),
	})

	return nil
}

func (d *dispatcher) host(pattern string) (*host, error) {
	if pattern == "" {
		return d.anyHost, nil
	}
	for _, known := range d.hosts {
		if known.pattern == pattern {
			return known, nil
		}
	}

	domain, err := parseDomain(pattern)
	if err != nil {
		return nil, err
	}

	added := &host{pattern: pattern, domain: domain, mux: http.NewServeMux()}
	d.hosts = append(d.hosts, added)

	return added, nil
}

var registeredAt = regexp.MustCompile(` \(registered at [^)]*\)`)

// register adds a pattern to a mux, which panics when the pattern doesn't
// parse or conflicts with another. The panic becomes the error, without the
// source locations, which are all this file.
func register(mux *http.ServeMux, pattern string, handler http.Handler) (err error) {
	defer func() {
		if value := recover(); value != nil {
			message := registeredAt.ReplaceAllString(fmt.Sprint(value), "")
			err = errors.New(strings.Join(strings.Fields(message), " "))
		}
	}()

	mux.Handle(pattern, handler)

	return nil
}

// pipeline returns the route's handler inside its middleware.
func (route *Route) pipeline() web.Handler {
	stack := web.Stack(slices.Clone(route.middleware))
	stack.Remove(route.without...)

	handler := route.handler
	if !route.raw {
		handler = func(r *web.Request) (*web.Response, error) {
			if err := r.ParseInput(); err != nil {
				return nil, err
			}

			return route.handler(r)
		}
	}
	handler = route.within(handler.Through(stack...))
	info := route.info()

	return func(r *web.Request) (*web.Response, error) {
		r.SetRoute(info, route.json)
		r.SetLimits(override(r.Limits(), route.limits))

		return handler(r)
	}
}

// A match is what a mux holds for a route. Serving it records the route in
// the [probe] instead of responding, so the dispatcher can run the route's
// handler itself and return its response as a value.
type match struct {
	route   *Route
	handler web.Handler
}

func (m *match) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.(*probe).matched = m
}

// A probe is the response writer a mux is served with. It keeps the match,
// or the Allow header of the mux's own 405, and discards everything else.
type probe struct {
	header  http.Header
	matched *match
}

func (p *probe) Header() http.Header         { return p.header }
func (p *probe) Write(b []byte) (int, error) { return len(b), nil }
func (p *probe) WriteHeader(int)             {}

// find returns the handler of the route in host that matches r, or the
// methods the path does answer. Serving the mux is what fills the request's
// path values.
func (h *host) find(r *web.Request) (handler web.Handler, allowed []string) {
	probe := &probe{header: http.Header{}}
	h.mux.ServeHTTP(probe, r.Request)
	if probe.matched != nil {
		return probe.matched.handler, nil
	}

	if allow := probe.header.Get("Allow"); allow != "" {
		allowed = strings.Split(allow, ", ")
	}

	return nil, allowed
}

func (d *dispatcher) dispatch(r *web.Request) (*web.Response, error) {
	hostname := r.Hostname()
	var allowed []string

	for _, host := range d.hosts {
		params, ok := host.domain.match(hostname)
		if !ok {
			continue
		}

		handler, methods := host.find(r)
		if handler != nil {
			for i := 0; i < len(params); i += 2 {
				r.SetPathValue(params[i], params[i+1])
			}

			return handler(r)
		}
		allowed = append(allowed, methods...)
	}

	handler, methods := d.anyHost.find(r)
	if handler != nil {
		return handler(r)
	}
	allowed = append(allowed, methods...)

	if len(allowed) > 0 {
		return methodNotAllowed(r, allowed)
	}
	if res := d.file(r); res != nil {
		return res, nil
	}
	for _, fallback := range d.fallbacks {
		if fallback.answers(r.URL.Path, hostname) {
			return fallback.handler(r)
		}
	}

	return nil, web.Abort(http.StatusNotFound)
}

func (f *fallback) answers(path, hostname string) bool {
	if f.domain != nil {
		if _, ok := f.domain.match(hostname); !ok {
			return false
		}
	}

	return path == f.prefix || strings.HasPrefix(path, f.prefix+"/")
}

// methodNotAllowed answers a path that has routes, but none for the
// request's method. An OPTIONS request learns the methods that would work.
func methodNotAllowed(r *web.Request, allowed []string) (*web.Response, error) {
	slices.Sort(allowed)
	allow := strings.Join(slices.Compact(allowed), ", ")

	if r.Method == http.MethodOptions {
		return web.NoContent().WithStatus(http.StatusOK).WithHeader("Allow", allow), nil
	}

	return nil, &web.Error{Status: http.StatusMethodNotAllowed, Header: http.Header{"Allow": {allow}}}
}
