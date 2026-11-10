// Package urls generates URLs to the application's paths and named routes,
// and signs URLs so the application can tell they haven't been changed.
//
// A handler takes its [Generator] from the request, which roots URLs at the
// host the visitor used:
//
//	link, err := r.URLs().Route("users.show", urls.Params{"user": 7})
package urls

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/laravel/go-framework/crypt"
)

var (
	// ErrInvalidSignature means a URL's signature is missing or doesn't
	// match the URL.
	ErrInvalidSignature = errors.New("urls: invalid signature")
	// ErrExpired means a signed URL is intact but past its expiry.
	ErrExpired = errors.New("urls: signed URL has expired")
)

// Params are the values for a route's parameters, by name. Values that match
// no parameter become the URL's query string.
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

// Route returns the URL to the route with the given name. It fails when no
// route has the name, when a required parameter is missing or empty, when
// an optional parameter has a value and one before it doesn't, or when a
// domain parameter isn't one host label.
func (g *Generator) Route(name string, params Params) (string, error) {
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
		if !hasParameter(route.Domain+route.URI, key) {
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

// SignedRoute returns the URL to a named route with a signature. The
// ValidateSignature middleware rejects the URL once anything in it changes.
// It fails as Route does, when params has a value named signature or
// expires, which a signed URL keeps for itself, and with
// [crypt.ErrMissingKey] when there is no Key.
func (g *Generator) SignedRoute(name string, params Params) (string, error) {
	return g.signedRoute(name, params, Params{})
}

// TemporarySignedRoute returns a signed URL that stops working after lifetime.
func (g *Generator) TemporarySignedRoute(name string, lifetime time.Duration, params Params) (string, error) {
	return g.signedRoute(name, params, Params{"expires": g.time().Add(lifetime).Unix()})
}

// signedRoute signs the URL to a named route with params and the signed
// URL's own parameters.
func (g *Generator) signedRoute(name string, params, signed Params) (string, error) {
	if g.Key == "" {
		return "", crypt.ErrMissingKey
	}
	for _, reserved := range []string{"signature", "expires"} {
		if _, ok := params[reserved]; ok {
			return "", fmt.Errorf("urls: route %q: %q is reserved in signed URLs, so rename the parameter", name, reserved)
		}
	}
	maps.Copy(signed, params)

	link, err := g.Route(name, signed)
	if err != nil {
		return "", err
	}

	separator := "?"
	if strings.Contains(link, "?") {
		separator = "&"
	}

	return link + separator + "signature=" + hex.EncodeToString(mac(g.Key, link)), nil
}

// Verify checks the signature of the URL made of the path and raw query a
// request arrived with. It returns [ErrInvalidSignature] or [ErrExpired] when
// the URL can't be trusted, and [crypt.ErrMissingKey] when there is no Key.
// The query parameters named in ignore may have changed, as those in
// g.Ignore may.
func (g *Generator) Verify(path, rawQuery string, ignore ...string) error {
	if g.Key == "" {
		return crypt.ErrMissingKey
	}

	var signature, expires string
	var signatures, expiries int
	var kept []string

	for pair := range strings.SplitSeq(rawQuery, "&") {
		name, value, _ := strings.Cut(pair, "=")
		switch {
		case name == "signature":
			signature = value
			signatures++
		case name == "expires":
			expires = value
			expiries++
			kept = append(kept, pair)
		case pair == "" || slices.Contains(g.Ignore, name) || slices.Contains(ignore, name):
		default:
			kept = append(kept, pair)
		}
	}
	if signatures != 1 || expiries > 1 {
		return ErrInvalidSignature
	}

	link := join(g.Root, path)
	if len(kept) > 0 {
		link += "?" + strings.Join(kept, "&")
	}

	given, err := hex.DecodeString(signature)
	if err != nil {
		return ErrInvalidSignature
	}
	valid := false
	for _, key := range append([]string{g.Key}, g.PreviousKeys...) {
		// Every key is checked, so the time taken doesn't say which matched.
		if hmac.Equal(given, mac(key, link)) {
			valid = true
		}
	}
	if !valid {
		return ErrInvalidSignature
	}

	if expiries == 1 {
		at, err := strconv.ParseInt(expires, 10, 64)
		if err != nil {
			return ErrInvalidSignature
		}
		if g.time().Unix() > at {
			return ErrExpired
		}
	}

	return nil
}

func (g *Generator) time() time.Time {
	if g.now != nil {
		return g.now()
	}

	return time.Now()
}

func mac(key, link string) []byte {
	hash := hmac.New(sha256.New, []byte(key))
	hash.Write([]byte(link))

	return hash.Sum(nil)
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
// its value from params. An empty value is a missing one, and an optional
// parameter can't have a value when one before it doesn't, since the path
// would put the value in the wrong place.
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
	value, ok := params[name]
	if !ok {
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
