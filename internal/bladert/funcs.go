package bladert

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html/template"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/internal/bladeval"
	"go.laravel.com/internal/scope"
	"go.laravel.com/internal/viewrequest"
	"go.laravel.com/storage"
	"go.laravel.com/validation"
	"go.laravel.com/view"
)

// A Scope is the data of a define that captures the variables around it:
// the view's data, and the variables by name.
type Scope struct {
	R any
	L map[string]any
}

// State is what one render of a Blade view keeps: its stacks, the @once
// blocks it rendered, and the components it's inside.
type State struct {
	mu         sync.Mutex
	nonce      string
	stacks     map[string]*stackContent
	once       map[string]bool
	components []any
}

type stackContent struct {
	prepends, pushes []template.HTML
}

type stateKey struct{}

// Start returns ctx with the state of a new render, unless ctx already
// renders one, as an included view does. It reports whether the render is
// new, and so must Finish its HTML.
func Start(ctx context.Context) (context.Context, *State, bool) {
	if s, ok := ctx.Value(stateKey{}).(*State); ok {
		return ctx, s, false
	}
	nonce := make([]byte, 8)
	_, _ = rand.Read(nonce)
	s := &State{nonce: hex.EncodeToString(nonce), stacks: map[string]*stackContent{}, once: map[string]bool{}}

	return context.WithValue(ctx, stateKey{}, s), s, true
}

func stateOf(ctx context.Context) (*State, error) {
	s, ok := ctx.Value(stateKey{}).(*State)
	if !ok {
		return nil, fmt.Errorf("blade: the view isn't rendering")
	}

	return s, nil
}

// placeholder returns where the stack's content goes once the render
// ends. Letters and digits read the same in every context html/template
// escapes for.
func (s *State) placeholder(name string) string {
	return "bladestack" + s.nonce + "x" + hex.EncodeToString([]byte(name))
}

var placeholders = regexp.MustCompile(`bladestack([0-9a-f]{16})x([0-9a-f]*)`)

// Finish replaces the placeholders of the render's stacks with their
// content.
func (s *State) Finish(html string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return placeholders.ReplaceAllStringFunc(html, func(match string) string {
		parts := placeholders.FindStringSubmatch(match)
		name, err := hex.DecodeString(parts[2])
		if parts[1] != s.nonce || err != nil {
			return match
		}
		var b strings.Builder
		if content, ok := s.stacks[string(name)]; ok {
			for _, html := range slices.Backward(content.prepends) {
				b.WriteString(string(html))
			}
			for _, html := range content.pushes {
				b.WriteString(string(html))
			}
		}

		return b.String()
	})
}

func (s *State) stack(name string) *stackContent {
	content, ok := s.stacks[name]
	if !ok {
		content = &stackContent{}
		s.stacks[name] = content
	}

	return content
}

// An ErrorBag is $errors: the validation errors a view shows.
type ErrorBag struct {
	errors validation.Errors
}

// Has reports whether any of the fields has an error, or whether there are
// any errors when no field is given.
func (b ErrorBag) Has(fields ...string) bool {
	if len(fields) == 0 {
		return b.Any()
	}

	return slices.ContainsFunc(fields, func(field string) bool { return len(b.errors.Messages(field)) > 0 })
}

// Any reports whether there are errors.
func (b ErrorBag) Any() bool {
	return len(b.errors) > 0
}

// First returns the field's first error, or the first of all errors.
func (b ErrorBag) First(field ...string) string {
	var messages []string
	if len(field) > 0 {
		messages = b.errors.Messages(field[0])
	} else {
		messages = b.All()
	}
	if len(messages) == 0 {
		return ""
	}

	return messages[0]
}

// Get returns the field's errors.
func (b ErrorBag) Get(field string) []string {
	return b.errors.Messages(field)
}

// All returns every error.
func (b ErrorBag) All() []string {
	var all []string
	for _, messages := range b.errors.All() {
		all = append(all, messages...)
	}

	return all
}

// Count returns the number of errors.
func (b ErrorBag) Count() int {
	return len(b.All())
}

// Auth is what auth() returns.
type Auth struct {
	user any
}

// User returns the logged-in user, or nil.
func (a Auth) User() any { return a.user }

// Check reports whether a user is logged in.
func (a Auth) Check() bool { return !bladeval.IsNil(a.user) }

// Guest reports whether no user is logged in.
func (a Auth) Guest() bool { return bladeval.IsNil(a.user) }

// ID returns the logged-in user's ID, or nil.
func (a Auth) ID() any { return get(a.user, "ID") }

// Funcs returns the functions that compiled views call, bound to ctx.
func Funcs(ctx context.Context, registry *Registry) template.FuncMap {
	current := viewrequest.Current(ctx)
	state := func() (*State, error) { return stateOf(current()) }

	return template.FuncMap{
		"bladeEcho": func(value any) any { return echo(registry, value) },
		"bladeRaw": func(value any) template.HTML {
			value = echo(registry, value)
			switch v := value.(type) {
			case template.HTML:
				return v
			case template.HTMLAttr:
				return template.HTML(v)
			}

			return template.HTML(display(value))
		},
		"bladeConcat": func(parts ...any) string {
			var b strings.Builder
			for _, part := range parts {
				b.WriteString(display(echoString(registry, part)))
			}

			return b.String()
		},
		"bladeArray":  bladeval.NewArray,
		"bladeSpread": spread,
		"bladeScope": func(root any, pairs ...any) Scope {
			locals := map[string]any{}
			for i := 0; i+1 < len(pairs); i += 2 {
				locals[pairs[i].(string)] = pairs[i+1]
			}

			return Scope{R: root, L: locals}
		},
		"bladeSlot": func(define string, data, attrs any) *lazySlot {
			return &lazySlot{define: define, data: data, attrs: attrs}
		},
		"bladeWith":  with,
		"bladeLoop":  func(items any, parent *Loop) ([]*Loop, error) { return loop(items, parent) },
		"bladeFor":   forRange,
		"bladeGet":   get,
		"bladeIndex": index,
		"bladeCall": func(obj any, name string, args ...any) (any, error) {
			return method(current(), obj, name, args)
		},
		"bladeCallSafe": func(obj any, name string, args ...any) (any, error) {
			if bladeval.IsNil(obj) {
				return nil, nil
			}

			return method(current(), obj, name, args)
		},
		"bladeEq":   equal,
		"bladeSame": same,
		"bladeLt":   func(a, b any) bool { return compare(a, b) < 0 },
		"bladeLe":   func(a, b any) bool { return compare(a, b) <= 0 },
		"bladeGt":   func(a, b any) bool { return compare(a, b) > 0 },
		"bladeGe":   func(a, b any) bool { return compare(a, b) >= 0 },
		"bladeCmp":  compare,
		"bladeAdd":  func(a, b any) (any, error) { return arithmetic("+", a, b) },
		"bladeSub":  func(a, b any) (any, error) { return arithmetic("-", a, b) },
		"bladeMul":  func(a, b any) (any, error) { return arithmetic("*", a, b) },
		"bladeDiv":  func(a, b any) (any, error) { return arithmetic("/", a, b) },
		"bladeMod":  func(a, b any) (any, error) { return arithmetic("%", a, b) },
		"bladePow":  func(a, b any) (any, error) { return arithmetic("**", a, b) },
		"bladeNeg":  func(a any) (any, error) { return arithmetic("-", 0, a) },
		"bladeCoalesce": func(a, b any) any {
			if bladeval.IsNil(a) {
				return b
			}

			return a
		},
		"bladeTruthy":  bladeval.Truthy,
		"bladeLiteral": func(text string) bladeval.Literal { return bladeval.Literal(text) },
		"bladeElvis": func(value, fallback any) any {
			if bladeval.Truthy(value) {
				return value
			}

			return fallback
		},
		"bladeTernary": func(cond, then, els any) any {
			if bladeval.Truthy(cond) {
				return then
			}

			return els
		},
		"bladeCast": cast,
		"bladeIsset": func(values ...any) bool {
			return !slices.ContainsFunc(values, bladeval.IsNil)
		},
		"bladeEmpty":  func(value any) bool { return !bladeval.Truthy(value) },
		"bladeIsNull": bladeval.IsNil,
		"bladeCount": func(value any) (int, error) {
			if c, ok := value.(interface{ Count() int }); ok {
				return c.Count(), nil
			}
			pairs, err := iterate(value)

			return len(pairs), err
		},
		"bladeUcfirst": func(s any) string { return ucfirst(display(s)) },
		"bladeLcfirst": func(s any) string { return lcfirst(display(s)) },
		"bladeTrim": func(s any, chars ...string) string {
			if len(chars) > 0 {
				return strings.Trim(display(s), chars[0])
			}

			return strings.TrimSpace(display(s))
		},
		"bladeStrlen": func(s any) int { return utf8.RuneCountInString(display(s)) },
		"bladeImplode": func(separator any, list ...any) (string, error) {
			if len(list) == 0 {
				separator, list = "", []any{separator}
			}
			result, _, err := collectionMethod(list[0], "Implode", []any{separator})
			if err != nil {
				return "", err
			}

			return display(result), nil
		},
		"bladeExplode": func(separator, s any) []string { return strings.Split(display(s), display(separator)) },
		"bladeJSON":    toJSON,
		"bladeJS": func(value any) (template.JS, error) {
			encoded, err := toJSON(value)

			return template.JS(encoded), err
		},
		"bladeInArray": func(needle, list any) (bool, error) {
			result, _, err := collectionMethod(list, "Contains", []any{needle})

			return result == true, err
		},
		"bladeKeys": func(list any) (any, error) {
			result, _, err := collectionMethod(list, "Keys", nil)
			return result, err
		},
		"bladeValues": func(list any) (any, error) {
			result, _, err := collectionMethod(list, "Values", nil)
			return result, err
		},
		"bladeNl2br":    func(s any) string { return strings.ReplaceAll(display(s), "\n", "<br />\n") },
		"bladeEscape":   func(s any) string { return template.HTMLEscapeString(display(s)) },
		"bladeRepeat":   func(s any, n int) string { return strings.Repeat(display(s), max(n, 0)) },
		"bladeContains": func(haystack, needle any) bool { return strings.Contains(display(haystack), display(needle)) },
		"bladeReplace": func(search, replace, subject any) string {
			return strings.ReplaceAll(display(subject), display(search), display(replace))
		},
		"bladeNumberFormat": numberFormat,
		"bladeClass": func(classes any) (template.HTMLAttr, error) {
			list, err := view.ClassList(classes)

			return template.HTMLAttr(`class="` + template.HTMLEscapeString(list) + `"`), err
		},
		"bladeStyle": func(value any) (template.HTMLAttr, error) {
			list, err := styles(value)

			return template.HTMLAttr(`style="` + template.HTMLEscapeString(list) + `"`), err
		},

		"bladeCtx":     func() context.Context { return current() },
		"bladeErrors":  func(errors validation.Errors) ErrorBag { return ErrorBag{errors} },
		"bladeAuth":    func(user any) Auth { return Auth{user} },
		"bladeRequest": func() any { return viewrequest.From(current()) },
		"bladeConfig": func(path string, fallback ...any) any {
			var value any = config.From(current())
			for _, name := range strings.Split(path, ".") {
				value = get(value, bladeval.ExportName(name))
			}
			if bladeval.IsNil(value) && len(fallback) > 0 {
				return fallback[0]
			}

			return value
		},
		"bladeEnv": func(names ...any) bool {
			env := string(config.From(current()).App.Env)
			return slices.ContainsFunc(names, func(name any) bool { return display(name) == env })
		},
		"bladeIf": func(name string, args ...any) (bool, error) {
			fn, ok := registry.ifs[name]
			if !ok {
				return false, fmt.Errorf("blade: there's no if directive named %s", name)
			}
			result, err := callValue(current(), fn, args)
			if err != nil {
				return false, fmt.Errorf("@%s: %w", name, err)
			}

			return result == true, nil
		},
		"bladeStatic": func(class, member string) (any, error) {
			value, ok := registry.exposed[class][member]
			if !ok {
				return nil, fmt.Errorf("blade: %s has no member %s", class, member)
			}

			return value, nil
		},
		"bladeStaticCall": func(class, member string, args ...any) (any, error) {
			value, ok := registry.exposed[class][member]
			if !ok {
				return nil, fmt.Errorf("blade: %s has no member %s", class, member)
			}
			fn := reflect.ValueOf(value)
			if fn.Kind() != reflect.Func {
				return nil, fmt.Errorf("blade: %s::%s isn't a function", class, member)
			}
			result, err := callValue(current(), fn, args)
			if err != nil {
				return nil, fmt.Errorf("%s::%s: %w", class, member, err)
			}

			return result, nil
		},
		"bladeInject": func(name string) (any, error) { return inject(current(), registry, name) },

		"bladePush": func(name any, html template.HTML) (template.HTML, error) {
			s, err := state()
			if err != nil {
				return "", err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			content := s.stack(display(name))
			content.pushes = append(content.pushes, html)

			return "", nil
		},
		"bladePrepend": func(name any, html template.HTML) (template.HTML, error) {
			s, err := state()
			if err != nil {
				return "", err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			content := s.stack(display(name))
			content.prepends = append(content.prepends, html)

			return "", nil
		},
		// The placeholder is JS so that a <script> doesn't quote it.
		"bladeStack": func(name any) (template.JS, error) {
			s, err := state()
			if err != nil {
				return "", err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			s.stack(display(name))

			return template.JS(s.placeholder(display(name))), nil
		},
		"bladeOnce": func(id any) (bool, error) {
			s, err := state()
			if err != nil {
				return false, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			key := display(id)
			if s.once[key] {
				return false, nil
			}
			s.once[key] = true

			return true, nil
		},
		"bladeProps": func(data, props any) (template.HTML, error) {
			return "", setProps(data, props)
		},
		"bladeAware": func(data, names any) (template.HTML, error) {
			s, err := state()
			if err != nil {
				return "", err
			}

			return "", aware(s, data, names)
		},
		"bladeEnd": func() (template.HTML, error) {
			s, err := state()
			if err != nil {
				return "", err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if len(s.components) > 0 {
				s.components = s.components[:len(s.components)-1]
			}

			return "", nil
		},
	}
}

// echo returns the value that {{ }} displays: a registered Stringable's
// text, a component's attributes and slots as HTML, or the value itself.
func echo(registry *Registry, value any) any {
	if value == nil {
		return ""
	}
	if fn, ok := registry.stringables[reflect.TypeOf(value)]; ok {
		return fn.Call([]reflect.Value{reflect.ValueOf(value)})[0].String()
	}
	switch v := value.(type) {
	case view.Attributes:
		return v.HTMLAttr()
	case interface{ ToHTML() template.HTML }:
		return v.ToHTML()
	case bool:
		return display(v)
	}
	if bladeval.IsNil(value) {
		return ""
	}

	return value
}

func echoString(registry *Registry, value any) any {
	switch v := echo(registry, value).(type) {
	case template.HTML:
		return string(v)
	case template.HTMLAttr:
		return string(v)
	default:
		return v
	}
}

func cast(to string, value any) (any, error) {
	switch to {
	case "int", "integer":
		i, _, _, ok := number(value)
		if !ok && !bladeval.IsNil(value) {
			return int64(0), nil
		}

		return i, nil
	case "float", "double":
		_, f, _, _ := number(value)

		return f, nil
	case "string":
		return display(value), nil
	case "bool", "boolean":
		return bladeval.Truthy(value), nil
	}

	return value, nil
}

// spread adds the {{ $attributes }} written in a component's tag to its
// attributes.
func spread(attrs any, spreads ...any) (*bladeval.Array, error) {
	result, err := bladeval.NewArray()
	if err != nil {
		return nil, err
	}
	for _, source := range append(spreads, attrs) {
		pairs, err := bladeval.Pairs(source)
		if err != nil {
			return nil, err
		}
		for _, p := range pairs {
			result.Set(p.Key, p.Value)
		}
	}

	return result, nil
}

// with returns an included view's data: the view's data, its variables,
// and the values given to the include, with their names exported.
func with(root any, sources ...any) (map[string]any, error) {
	data, err := toMap(root)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		values, err := bladeval.StringMap(source)
		if err != nil {
			return nil, err
		}
		for name, value := range values {
			data[bladeval.ExportName(name)] = value
		}
	}

	return data, nil
}

// inject resolves @inject's name: a registered injection, a built-in
// service, a registered services value by type name, or a field of one.
func inject(ctx context.Context, registry *Registry, name string) (any, error) {
	if resolve, ok := registry.injects[name]; ok {
		return resolve(ctx), nil
	}
	switch name {
	case "config":
		return config.From(ctx), nil
	case "db":
		return db.From(ctx), nil
	case "storage":
		return storage.From(ctx), nil
	}
	app, ok := scope.Find[interface{ Services() []any }](ctx)
	if !ok {
		return nil, fmt.Errorf("@inject(%q): the view isn't rendering for an application", name)
	}
	services := app.Services()
	for _, s := range slices.Backward(services) {
		t := reflect.TypeOf(s)
		for t != nil && t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t != nil && t.Name() == name {
			return s, nil
		}
	}
	for _, s := range slices.Backward(services) {
		v := reflect.ValueOf(s)
		for v.Kind() == reflect.Pointer && !v.IsNil() {
			v = v.Elem()
		}
		if v.Kind() == reflect.Struct {
			if f := v.FieldByName(name); f.IsValid() && f.CanInterface() {
				return f.Interface(), nil
			}
		}
	}
	names := slices.Sorted(maps.Keys(registry.injects))

	return nil, fmt.Errorf("@inject(%q): no service is named %s: add a %s field to your services, or register it with blade.Inject (registered: %s)", name, name, name, strings.Join(names, ", "))
}
