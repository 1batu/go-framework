package routing

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/laravel/go-framework/web"
)

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// expand returns the [http.ServeMux] paths a route's URI stands for, and
// its parameters' names. A URI with optional parameters is one path for
// each form: /posts/{post?} is /posts/{post} and /posts.
func expand(uri string) (paths, params []string, err error) {
	if strings.ContainsAny(uri, " \t") {
		return nil, nil, errors.New("a route's path can't contain spaces")
	}
	if uri == "/" {
		return []string{"/{$}"}, nil, nil
	}

	segments := strings.Split(strings.TrimPrefix(uri, "/"), "/")
	required := len(segments)
	for i, segment := range segments {
		name, kind, err := parseSegment(segment)
		if err != nil {
			return nil, nil, err
		}

		switch {
		case kind == optional:
			required = min(required, i)
			segments[i] = "{" + name + "}"
		case required < len(segments):
			return nil, nil, fmt.Errorf("only the last parameters of a path may be optional, and %q follows one", segment)
		case kind == wildcard && i < len(segments)-1:
			return nil, nil, fmt.Errorf("%q matches the rest of the path, so it must come last", segment)
		}

		if kind != literal {
			if slices.Contains(params, name) {
				return nil, nil, fmt.Errorf("the parameter %q appears twice", name)
			}
			params = append(params, name)
		}
	}

	for n := len(segments); n >= max(required, 1); n-- {
		paths = append(paths, "/"+strings.Join(segments[:n], "/"))
	}
	if required == 0 {
		paths = append(paths, "/{$}")
	}

	return paths, params, nil
}

type kind int

const (
	literal kind = iota
	parameter
	optional
	wildcard
)

func parseSegment(segment string) (name string, k kind, err error) {
	if segment == "" {
		return "", literal, errors.New("a path can't have an empty segment")
	}
	if !strings.ContainsAny(segment, "{}") {
		return "", literal, nil
	}
	if !strings.HasPrefix(segment, "{") || !strings.HasSuffix(segment, "}") {
		return "", literal, fmt.Errorf("%q mixes text and a parameter: a parameter fills a whole segment, as in /users/{user}", segment)
	}

	name, k = segment[1:len(segment)-1], parameter
	if trimmed, ok := strings.CutSuffix(name, "?"); ok {
		name, k = trimmed, optional
	} else if trimmed, ok := strings.CutSuffix(name, "..."); ok {
		name, k = trimmed, wildcard
	}
	if !identifier.MatchString(name) {
		return "", literal, fmt.Errorf("%q isn't a parameter: write {name}, {name?}, or {name...}, where name has letters, digits, and underscores", segment)
	}

	return name, k, nil
}

// A domain is a host pattern, such as {account}.example.com.
type domain struct {
	labels []string
}

func parseDomain(pattern string) (*domain, error) {
	labels := strings.Split(pattern, ".")
	for i, label := range labels {
		name, isParameter := domainParameter(label)
		switch {
		case isParameter && !identifier.MatchString(name):
			return nil, fmt.Errorf("%q isn't a domain parameter: write {name}", label)
		case !isParameter && !isHostLabel(label):
			return nil, fmt.Errorf("the domain %q must be host labels or {parameters}, without a scheme or a port", pattern)
		case !isParameter:
			labels[i] = strings.ToLower(label)
		}
	}

	return &domain{labels: labels}, nil
}

func (d *domain) params() []string {
	var names []string
	for _, label := range d.labels {
		if name, ok := domainParameter(label); ok {
			names = append(names, name)
		}
	}

	return names
}

// match reports whether host fits the pattern, and returns its parameters
// as name and value pairs.
func (d *domain) match(host string) (params []string, ok bool) {
	labels := strings.Split(strings.ToLower(host), ".")
	if len(labels) != len(d.labels) {
		return nil, false
	}

	for i, label := range d.labels {
		name, isParameter := domainParameter(label)
		switch {
		case isParameter && isHostLabel(labels[i]):
			params = append(params, name, labels[i])
		case label != labels[i]:
			return nil, false
		}
	}

	return params, true
}

func domainParameter(label string) (string, bool) {
	if strings.HasPrefix(label, "{") && strings.HasSuffix(label, "}") {
		return label[1 : len(label)-1], true
	}

	return "", false
}

func isHostLabel(label string) bool {
	if label == "" {
		return false
	}
	for _, char := range []byte(label) {
		isLetter := char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z'
		if !isLetter && (char < '0' || char > '9') && char != '-' && char != '_' {
			return false
		}
	}

	return true
}

var placeholder = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)(\?|\.\.\.)?\}`)

// destination fills a redirect's destination with the request's parameters.
// An optional parameter the request left out takes its segment's slash with
// it, so /old/{page?} to /posts/{page?} sends /old to /posts.
func destination(to string, r *web.Request) string {
	var filled strings.Builder
	end := 0
	for _, match := range placeholder.FindAllStringSubmatchIndex(to, -1) {
		before := to[end:match[0]]
		name, suffix := to[match[2]:match[3]], ""
		if match[4] >= 0 {
			suffix = to[match[4]:match[5]]
		}
		end = match[1]

		value := r.PathValue(name)
		endsSegment := end == len(to) || strings.ContainsRune("/?#", rune(to[end]))
		if value == "" && suffix == "?" && endsSegment {
			before = strings.TrimSuffix(before, "/")
		}
		filled.WriteString(before)

		if suffix != "..." {
			filled.WriteString(url.PathEscape(value))
			continue
		}
		segments := strings.Split(value, "/")
		for i, segment := range segments {
			segments[i] = url.PathEscape(segment)
		}
		filled.WriteString(strings.Join(segments, "/"))
	}
	filled.WriteString(to[end:])

	if location := filled.String(); location != "" && location[0] != '?' && location[0] != '#' {
		return location
	}

	return "/" + filled.String()
}

// checkDestination reports a redirect destination that uses a parameter its
// route doesn't have.
func checkDestination(to string, params []string) error {
	for _, groups := range placeholder.FindAllStringSubmatch(to, -1) {
		if !slices.Contains(params, groups[1]) {
			return fmt.Errorf("it redirects to %q, but the route has no %q parameter", to, groups[1])
		}
	}

	return nil
}
