// Package urls generates URLs to the application's paths and named routes,
// and signs URLs so the application can tell they haven't been changed.
//
// A handler takes its [Generator] from the request, which roots URLs at the
// host the visitor used:
//
//	link, err := r.URLs().Route("users.show", "user", 7)
package urls

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"time"
)

// Params are the values for a route's parameters, by name. A route's
// parameters are usually given as names and values in pairs, as in
// Route("posts.show", "post", 7). Pass one Params instead when your code
// builds the parameters as it runs. Values that match
// no parameter become the URL's query string. A nil value is left out, as
// if it weren't given, and so is an empty value for an optional parameter.
//
// Each value is formatted as [fmt.Sprint] does, so a type with a String
// method decides how it appears, and then escaped, so a value with a space
// or a slash can't change the URL's shape. A wildcard parameter keeps its
// slashes. A slice in the query string repeats its key, as in
// tags[]=go&tags[]=web. A domain parameter appears in lowercase.
type Params map[string]any

// A Route is what the generator needs to know about a named route.
type Route struct {
	// URI is the route's path, such as /users/{user}.
	URI string
	// Domain is the route's host, such as {account}.example.com, or "" for a
	// route that answers on any host.
	Domain string
}

// A Generator builds URLs.
type Generator struct {
	// Root is the scheme and host that URLs start with, such as
	// https://example.com.
	Root string
	// Key signs URLs. It is the application key as written in APP_KEY.
	Key string
	// PreviousKeys are keys that signed URLs before Key did. Their
	// signatures stay valid.
	PreviousKeys []string
	// Ignore names query parameters that may change without breaking a
	// signature, such as utm_source.
	Ignore []string
	// Lookup finds a route by its name.
	Lookup func(name string) (Route, bool)

	now func() time.Time
}

// WithRoot returns a copy of g whose URLs start with root.
func (g *Generator) WithRoot(root string) *Generator {
	clone := *g
	clone.Root = root

	return &clone
}

// To returns the URL to path. A path that is already a URL, such as
// https://laravel.com, //cdn.example.com/app.js, mailto:taylor@laravel.com,
// or #comments, is returned unchanged.
func (g *Generator) To(path string) string {
	if link, err := url.Parse(path); err == nil && (link.Scheme != "" || link.Host != "") || strings.HasPrefix(path, "#") {
		return path
	}

	return normalizeRoot(g.Root) + "/" + strings.TrimLeft(path, "/")
}

// Route returns the URL to the route with the given name. Give its
// parameters as names and values in pairs, or as one [Params]:
//
//	link, err := r.URLs().Route("posts.show", "post", post.ID)
//
// It fails when no route has the name, when the parameters aren't pairs,
// when a required parameter is missing or empty, when an optional
// parameter has a value and one before it doesn't, or when a domain
// parameter isn't one host label.
func (g *Generator) Route(name string, params ...any) (string, error) {
	values, err := paramsOf(params)
	if err != nil {
		return "", fmt.Errorf("urls: route %q: %w", name, err)
	}

	return g.route(name, values)
}

// paramsOf reads a route's parameters: one Params, or names and values in
// pairs.
func paramsOf(params []any) (Params, error) {
	if len(params) == 1 {
		if values, ok := params[0].(Params); ok {
			return values, nil
		}
	}
	if len(params)%2 != 0 {
		return nil, errors.New("give the parameters as names and values in pairs, or as one urls.Params")
	}

	values := make(Params, len(params)/2)
	for i := 0; i < len(params); i += 2 {
		key, ok := params[i].(string)
		if !ok {
			return nil, fmt.Errorf("the parameter name %v isn't a string", params[i])
		}
		values[key] = params[i+1]
	}

	return values, nil
}

// route returns the URL to the named route with its parameters.
func (g *Generator) route(name string, params Params) (string, error) {
	var route Route
	ok := false
	if g.Lookup != nil {
		route, ok = g.Lookup(name)
	}
	if !ok {
		return "", fmt.Errorf("urls: no route is named %q", name)
	}

	query := url.Values{}
	for key, value := range params {
		if value != nil && !hasParameter(route.Domain+route.URI, key) {
			addQuery(query, key, value)
		}
	}

	path, err := fill(route.URI, params)
	if err != nil {
		return "", fmt.Errorf("urls: route %q: %w", name, err)
	}

	root := g.Root
	if route.Domain != "" {
		host, err := fillDomain(route.Domain, params)
		if err != nil {
			return "", fmt.Errorf("urls: route %q: %w", name, err)
		}
		root = withHost(root, host)
	}

	link := join(root, path)
	if len(query) > 0 {
		link += "?" + query.Encode()
	}

	return link, nil
}

// normalizeRoot lowercases the scheme and host and drops the scheme's default
// port, so a URL is signed and verified in one form.
func normalizeRoot(root string) string {
	root = strings.ToLower(strings.TrimRight(root, "/"))
	if rest, ok := strings.CutPrefix(root, "http://"); ok {
		return "http://" + strings.TrimSuffix(rest, ":80")
	}
	if rest, ok := strings.CutPrefix(root, "https://"); ok {
		return "https://" + strings.TrimSuffix(rest, ":443")
	}

	return root
}

// join puts path on root in the one form that a route's URL is signed and
// verified in, without a trailing slash, so the home page is the root alone.
func join(root, path string) string {
	return normalizeRoot(root) + strings.TrimRight(path, "/")
}

// withHost swaps the host in root for host, keeping the scheme and the port.
func withHost(root, host string) string {
	parsed, err := url.Parse(root)
	if err != nil {
		return root
	}
	if port := parsed.Port(); port != "" {
		host += ":" + port
	}

	return parsed.Scheme + "://" + host
}

// fill replaces each {name}, {name?}, and {name...} in a route's path with
// its value from params. A nil or empty value is a missing one, and an
// optional parameter can't have a value when one before it doesn't, since
// the path would put the value in the wrong place.
func fill(pattern string, params Params) (string, error) {
	segments := strings.Split(pattern, "/")
	filled := make([]string, 0, len(segments))
	leftOut := ""

	for _, segment := range segments {
		name, kind := parameter(segment)
		if kind == literal {
			filled = append(filled, segment)
			continue
		}

		value, given := valueOf(params, name)
		switch {
		case !given && kind == optional:
			leftOut = cmp.Or(leftOut, name)
		case !given:
			return "", fmt.Errorf("missing the %q parameter", name)
		case leftOut != "":
			return "", fmt.Errorf("%q is given, but %q before it isn't", name, leftOut)
		case kind == wildcard:
			parts := strings.Split(value, "/")
			for i, part := range parts {
				parts[i] = url.PathEscape(part)
			}
			filled = append(filled, strings.Join(parts, "/"))
		default:
			filled = append(filled, url.PathEscape(value))
		}
	}

	return strings.Join(filled, "/"), nil
}

// fillDomain replaces each {name} in a route's domain with its value from
// params, which must be one host label.
func fillDomain(pattern string, params Params) (string, error) {
	labels := strings.Split(pattern, ".")
	for i, label := range labels {
		name, kind := parameter(label)
		if kind == literal {
			continue
		}

		value, given := valueOf(params, name)
		if !given {
			return "", fmt.Errorf("missing the %q parameter", name)
		}
		if !isHostLabel(value) {
			return "", fmt.Errorf("the domain parameter %q must be one host label, such as acme, not %q", name, value)
		}
		labels[i] = strings.ToLower(value)
	}

	return strings.Join(labels, "."), nil
}

// valueOf returns a parameter's value as text, and whether it has one.
func valueOf(params Params, name string) (string, bool) {
	value := params[name]
	if value == nil {
		return "", false
	}

	text := fmt.Sprint(value)

	return text, text != ""
}

func isHostLabel(label string) bool {
	return strings.Trim(label, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") == ""
}

type kind int

const (
	literal kind = iota
	required
	optional
	wildcard
)

func parameter(part string) (string, kind) {
	if !strings.HasPrefix(part, "{") || !strings.HasSuffix(part, "}") {
		return "", literal
	}

	name := part[1 : len(part)-1]
	if name, ok := strings.CutSuffix(name, "?"); ok {
		return name, optional
	}
	if name, ok := strings.CutSuffix(name, "..."); ok {
		return name, wildcard
	}

	return name, required
}

func hasParameter(pattern, name string) bool {
	return strings.Contains(pattern, "{"+name+"}") ||
		strings.Contains(pattern, "{"+name+"?}") ||
		strings.Contains(pattern, "{"+name+"...}")
}

// addQuery adds a value to the query string, repeating a slice's items
// under key[]. A slice type with a String method, such as net.IP, is one
// value.
func addQuery(query url.Values, key string, value any) {
	list := reflect.ValueOf(value)
	if _, ok := value.(fmt.Stringer); ok || list.Kind() != reflect.Slice {
		query.Set(key, fmt.Sprint(value))
		return
	}

	for i := range list.Len() {
		query.Add(key+"[]", fmt.Sprint(list.Index(i).Interface()))
	}
}
