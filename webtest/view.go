package webtest

import (
	"reflect"
	"strconv"
	"strings"

	"github.com/google/go-cmp/cmp"
)

// AssertViewIs checks that the response rendered the view named name, such
// as posts.show.
func (res *Response) AssertViewIs(name string) *Response {
	res.t.Helper()

	if got, _, ok := res.view(); ok && got != name {
		res.fail("the response rendered the view %q, want %q", got, name)
	}

	return res
}

// AssertViewHas checks the value at a dot path in the data the handler gave
// the view, read as the view reads it: a map's key, a struct's field, or a
// list's index, as in Post.Title or posts.0.Title. want may be any value
// that encodes to the same JSON:
//
//	client.Get("/posts/1").AssertViewIs("posts.show").AssertViewHas("Title", "Hello")
func (res *Response) AssertViewHas(path string, want any) *Response {
	res.t.Helper()

	got, ok := res.viewValue(path)
	if !ok {
		return res
	}
	if diff := cmp.Diff(normalize(res.t, want), normalize(res.t, got)); diff != "" {
		res.fail("the view's data at %q differs (-want +got):\n%s", path, diff)
	}

	return res
}

// AssertViewWhere checks that the value at a dot path in the view's data, as
// [Response.AssertViewHas] reads it, is a T that passes check. The path ""
// is the whole of the data:
//
//	res.AssertViewWhere("Posts", func(posts []models.Post) bool { return len(posts) == 3 })
func (res *Response) AssertViewWhere[T any](path string, check func(T) bool) *Response {
	res.t.Helper()

	got, ok := res.viewValue(path)
	if !ok {
		return res
	}
	value, ok := got.(T)
	switch {
	case !ok:
		res.fail("the view's data at %q is a %T, not a %s", path, got, reflect.TypeFor[T]())
	case !check(value):
		res.fail("the view's data at %q is %v, which fails the check", path, got)
	}

	return res
}

// AssertViewPresent checks that the view's data has a value at a dot path,
// as [Response.AssertViewHas] reads it, whatever the value is.
func (res *Response) AssertViewPresent(path string) *Response {
	res.t.Helper()

	res.viewValue(path)

	return res
}

// AssertViewMissing checks that the view's data has nothing at a dot path,
// as [Response.AssertViewHas] reads it.
func (res *Response) AssertViewMissing(path string) *Response {
	res.t.Helper()

	if _, data, ok := res.view(); ok {
		if got, found := lookup(data, path); found {
			res.fail("the view's data has %v at %q, want nothing", got, path)
		}
	}

	return res
}

// view returns the name and data of the view the response rendered.
func (res *Response) view() (string, any, bool) {
	res.t.Helper()

	if res.Request == nil {
		res.fail("the handler isn't an application, so the test can't see its view")
		return "", nil, false
	}
	name, data, ok := res.Request.RenderedView()
	if !ok {
		res.fail("the response rendered no view")
	}

	return name, data, ok
}

func (res *Response) viewValue(path string) (any, bool) {
	res.t.Helper()

	_, data, ok := res.view()
	if !ok {
		return nil, false
	}
	got, found := lookup(data, path)
	if !found {
		res.fail("the view's data has nothing at %q", path)
	}

	return got, found
}

// lookup returns the value at a dot path in data: a map's key, a struct's
// exported field, or a list's index. The path "" is data itself.
func lookup(data any, path string) (any, bool) {
	if path == "" {
		return data, true
	}

	v := reflect.ValueOf(data)
	for segment := range strings.SplitSeq(path, ".") {
		for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
			if v.IsNil() {
				return nil, false
			}
			v = v.Elem()
		}
		switch v.Kind() {
		case reflect.Map:
			if v.Type().Key().Kind() != reflect.String {
				return nil, false
			}
			v = v.MapIndex(reflect.ValueOf(segment).Convert(v.Type().Key()))
		case reflect.Struct:
			field, ok := v.Type().FieldByName(segment)
			if !ok || !field.IsExported() {
				return nil, false
			}
			var err error
			if v, err = v.FieldByIndexErr(field.Index); err != nil {
				return nil, false
			}
		case reflect.Slice, reflect.Array:
			i, err := strconv.Atoi(segment)
			if err != nil || i < 0 || i >= v.Len() {
				return nil, false
			}
			v = v.Index(i)
		default:
			return nil, false
		}
		if !v.IsValid() {
			return nil, false
		}
	}
	if !v.CanInterface() {
		return nil, false
	}

	return v.Interface(), true
}
