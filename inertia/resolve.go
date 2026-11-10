package inertia

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/laravel/go-framework/web"
)

// Request headers that the Inertia client sends.
const (
	headerInertia          = "X-Inertia"
	headerVersion          = "X-Inertia-Version"
	headerPartialComponent = "X-Inertia-Partial-Component"
	headerPartialData      = "X-Inertia-Partial-Data"
	headerPartialExcept    = "X-Inertia-Partial-Except"
	headerReset            = "X-Inertia-Reset"
	headerErrorBag         = "X-Inertia-Error-Bag"
	headerExceptOnce       = "X-Inertia-Except-Once-Props"
	headerLocation         = "X-Inertia-Location"
	headerRedirect         = "X-Inertia-Redirect"
)

// metadata is what the page object says about its props.
type metadata struct {
	SharedProps    []string            `json:"sharedProps,omitempty"`
	MergeProps     []string            `json:"mergeProps,omitempty"`
	PrependProps   []string            `json:"prependProps,omitempty"`
	DeepMergeProps []string            `json:"deepMergeProps,omitempty"`
	MatchPropsOn   []string            `json:"matchPropsOn,omitempty"`
	DeferredProps  map[string][]string `json:"deferredProps,omitempty"`
	RescuedProps   []string            `json:"rescuedProps,omitempty"`
	OnceProps      map[string]onceProp `json:"onceProps,omitempty"`
}

type onceProp struct {
	Prop      string `json:"prop"`
	ExpiresAt *int64 `json:"expiresAt"`
}

// resolver turns a page's props into the values the client receives, as
// the request's partial reload headers ask.
type resolver struct {
	r       *web.Request
	partial bool
	inertia bool
	only    []string
	except  []string
	reset   []string
	loaded  []string

	meta metadata
}

func newResolver(r *web.Request, component string) *resolver {
	return &resolver{
		r:       r,
		partial: r.Header.Get(headerPartialComponent) == component,
		inertia: r.Header.Get(headerInertia) != "",
		only:    list(r.Header.Get(headerPartialData)),
		except:  list(r.Header.Get(headerPartialExcept)),
		reset:   list(r.Header.Get(headerReset)),
		loaded:  list(r.Header.Get(headerExceptOnce)),
		meta:    metadata{DeferredProps: map[string][]string{}, OnceProps: map[string]onceProp{}},
	}
}

func list(header string) []string {
	if header == "" {
		return nil
	}

	var items []string
	for item := range strings.SplitSeq(header, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}

	return items
}

// resolve returns the page's props, with the shared props first so the
// page's own replace them. The keys merge before their dots are unpacked,
// so a page's auth.can joins a shared auth.user.
func (rs *resolver) resolve(ctx context.Context, shared, props Props) (map[string]any, error) {
	for key := range shared {
		name, _, _ := strings.Cut(key, ".")
		if !slices.Contains(rs.meta.SharedProps, name) {
			rs.meta.SharedProps = append(rs.meta.SharedProps, name)
		}
	}
	slices.Sort(rs.meta.SharedProps)

	all := maps.Clone(shared)
	maps.Copy(all, props)

	return rs.props(ctx, unpack(all), "", false)
}

func (rs *resolver) props(ctx context.Context, props map[string]any, prefix string, parentResolved bool) (map[string]any, error) {
	result := make(map[string]any, len(props))
	for _, key := range slices.Sorted(maps.Keys(props)) {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}

		value := props[key]
		prop, isProp := value.(*Prop)
		if rs.partial && !(isProp && prop.always) && !parentResolved && !rs.wanted(path) {
			continue
		}
		if !rs.partial && isProp && rs.skipsFullVisit(prop, path) {
			continue
		}

		resolved, err := rs.value(ctx, value)
		if err != nil {
			if isProp && prop.rescue {
				rs.r.Report(err)
				rs.meta.RescuedProps = append(rs.meta.RescuedProps, path)
				continue
			}
			return nil, err
		}

		// A Func may return a Prop, which then takes part like one.
		if inner, ok := resolved.(*Prop); ok {
			prop, isProp = inner, true
			if !rs.partial && rs.skipsFullVisit(prop, path) {
				continue
			}
			if resolved, err = rs.value(ctx, prop); err != nil {
				return nil, err
			}
		}
		if isProp {
			rs.collect(prop, path)
		}

		if nested, ok := asMap(resolved); ok {
			_, wasMap := asMap(value)
			if result[key], err = rs.props(ctx, nested, path, parentResolved || !wasMap); err != nil {
				return nil, err
			}
			continue
		}
		result[key] = resolved
	}

	return result, nil
}

// value runs a Func and unwraps a Prop, once.
func (rs *resolver) value(ctx context.Context, value any) (any, error) {
	if prop, ok := value.(*Prop); ok {
		value = prop.value
	}
	if fn, ok := asFunc(value); ok {
		return fn(ctx)
	}

	return value, nil
}

func asFunc(value any) (Func, bool) {
	switch value := value.(type) {
	case Func:
		return value, true
	case func(context.Context) (any, error):
		return value, true
	}

	return nil, false
}

func asMap(value any) (map[string]any, bool) {
	switch value := value.(type) {
	case Props:
		return value, true
	case map[string]any:
		return value, true
	}

	return nil, false
}

// skipsFullVisit reports whether a full visit leaves the prop out, and
// records what the client needs to know about it.
func (rs *resolver) skipsFullVisit(prop *Prop, path string) bool {
	switch {
	case prop.skipsFirstLoad():
		if prop.deferred && !rs.alreadyLoaded(prop, path) {
			rs.meta.DeferredProps[prop.group] = append(rs.meta.DeferredProps[prop.group], path)
		}
		rs.collectMerge(prop, path)
		rs.collectOnce(prop, path)
		return true
	case rs.inertia && rs.alreadyLoaded(prop, path):
		rs.collectOnce(prop, path)
		return true
	}

	return false
}

func (rs *resolver) alreadyLoaded(prop *Prop, path string) bool {
	return prop.once && !prop.fresh && slices.Contains(rs.loaded, path)
}

func (rs *resolver) collect(prop *Prop, path string) {
	rs.collectMerge(prop, path)
	rs.collectOnce(prop, path)
}

func (rs *resolver) collectMerge(prop *Prop, path string) {
	if prop.merge == noMerge || slices.Contains(rs.reset, path) || rs.partial && !rs.inMetadata(path) {
		return
	}

	switch prop.merge {
	case appendItems:
		rs.meta.MergeProps = append(rs.meta.MergeProps, path)
	case prependItems:
		rs.meta.PrependProps = append(rs.meta.PrependProps, path)
	case deepMerge:
		rs.meta.DeepMergeProps = append(rs.meta.DeepMergeProps, path)
	}
	for _, field := range prop.matchOn {
		rs.meta.MatchPropsOn = append(rs.meta.MatchPropsOn, path+"."+field)
	}
}

func (rs *resolver) collectOnce(prop *Prop, path string) {
	if !prop.once || rs.partial && !rs.inMetadata(path) {
		return
	}

	once := onceProp{Prop: path}
	if !prop.expires.IsZero() {
		at := prop.expires.UnixMilli()
		once.ExpiresAt = &at
	}
	rs.meta.OnceProps[path] = once
}

// wanted reports whether a partial reload asks for the prop at path, or for
// a prop inside it.
func (rs *resolver) wanted(path string) bool {
	if rs.only != nil && !within(path, rs.only) && !slices.ContainsFunc(rs.only, func(only string) bool {
		return strings.HasPrefix(only, path+".")
	}) {
		return false
	}

	return rs.except == nil || !within(path, rs.except)
}

func (rs *resolver) inMetadata(path string) bool {
	return (rs.only == nil || within(path, rs.only)) && (rs.except == nil || !within(path, rs.except))
}

// within reports whether path is one of the paths or inside one.
func within(path string, paths []string) bool {
	return slices.ContainsFunc(paths, func(parent string) bool {
		return path == parent || strings.HasPrefix(path, parent+".")
	})
}

// unpack returns props with each dotted key, such as auth.user, set as a
// nested prop.
func unpack(props Props) map[string]any {
	result := make(map[string]any, len(props))
	for _, key := range slices.Sorted(maps.Keys(props)) {
		if !strings.Contains(key, ".") {
			result[key] = props[key]
		}
	}
	for _, key := range slices.Sorted(maps.Keys(props)) {
		if strings.Contains(key, ".") {
			set(result, strings.Split(key, "."), props[key])
		}
	}

	return result
}

// set sets value at the path of segments inside node. It copies the maps on
// the path, so the props a handler passed stay as they were. A Func on the
// path keeps its laziness: the value joins its result when it runs.
func set(node map[string]any, segments []string, value any) {
	key := segments[0]
	if len(segments) == 1 {
		node[key] = value
		return
	}

	if fn, ok := asFunc(node[key]); ok {
		node[key] = Func(func(ctx context.Context) (any, error) {
			resolved, err := fn(ctx)
			if err != nil {
				return nil, err
			}
			nested := branch(resolved)
			set(nested, segments[1:], value)

			return nested, nil
		})
		return
	}

	nested := branch(node[key])
	node[key] = nested
	set(nested, segments[1:], value)
}

// branch returns a copy of value to set nested props in when it is a map,
// and an empty map when it isn't.
func branch(value any) map[string]any {
	if m, ok := asMap(value); ok && m != nil {
		return maps.Clone(m)
	}

	return map[string]any{}
}
