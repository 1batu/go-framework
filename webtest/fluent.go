package webtest

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// A JSON is a JSON value under test, which [Response.AssertJSONMatches]
// and [Response.AssertInertiaMatches] pass to a function. Each assertion
// reports a failure on the test and returns the JSON, so assertions chain:
//
//	client.GetJSON("/api/users").AssertJSONMatches(func(j *webtest.JSON) {
//		j.Count("data", 2).
//			First("data", func(user *webtest.JSON) { user.Equals("name", "Taylor").Missing("password").Etc() }).
//			Each("data", func(user *webtest.JSON) { user.Where("id", func(id int) bool { return id > 0 }).Etc() }).
//			Scope("meta", func(meta *webtest.JSON) { meta.Equals("total", 2) })
//	})
//
// Paths are dot paths, such as data.0.name, where a list's items count from
// 0. Inside [JSON.Scope], [JSON.First], and [JSON.Each], paths start at the
// scoped value, and the path "" is the value itself.
//
// Each function must check every key of the object or list it was given,
// or call [JSON.Etc] to allow the others. An assertion checks the key its
// path starts with.
type JSON struct {
	res *Response
	// value is the whole JSON, and name says what it is in a failure.
	value any
	name  string
	// path is where the value this JSON checks sits in the whole JSON.
	path string
	// seen are the keys of the value that assertions have checked.
	seen map[string]bool
	etc  bool
}

// Has checks that the path has a value, which may be null.
func (j *JSON) Has(path string) *JSON {
	j.res.t.Helper()

	j.expect(path)

	return j
}

// HasAny checks that at least one of the paths has a value.
func (j *JSON) HasAny(paths ...string) *JSON {
	j.res.t.Helper()

	found := false
	for _, path := range paths {
		if _, ok := j.get(path); ok {
			found = true
		}
	}
	if !found {
		full := make([]string, len(paths))
		for i, path := range paths {
			full[i] = join(j.path, path)
		}
		j.res.fail("want %s to have one of %q", j.name, full)
	}

	return j
}

// Missing checks that the path has no value. A null is a value.
func (j *JSON) Missing(path string) *JSON {
	j.res.t.Helper()

	if got, found := j.get(path); found {
		j.res.fail("want %s to have nothing, but it's %s", j.where(path), encode(got))
	}

	return j
}

// Equals checks that the value at the path equals want, which may be any
// value that encodes to JSON. Objects match in any key order, and lists in
// the same order.
func (j *JSON) Equals(path string, want any) *JSON {
	j.res.t.Helper()

	got, ok := j.expect(path)
	if !ok {
		return j
	}
	expected := normalize(j.res.t, want)
	if diff := difference(got, expected, join(j.path, path), exact); diff != "" {
		j.res.fail("want %s to be %s, but %s", j.where(path), encode(expected), diff)
	}

	return j
}

// Where checks that the value at the path decodes into a T that passes
// check. To check only the type, return true:
//
//	j.Where("age", func(age int) bool { return age >= 18 })
//	j.Where("nickname", func(*string) bool { return true })
func (j *JSON) Where[T any](path string, check func(T) bool) *JSON {
	j.res.t.Helper()

	got, ok := j.expect(path)
	if !ok {
		return j
	}
	if problem := passes(got, check); problem != "" {
		j.res.fail("%s %s", j.where(path), problem)
	}

	return j
}

// Contains checks that the list or object at the path has an item equal to
// item, which may be any value that encodes to JSON.
func (j *JSON) Contains(path string, item any) *JSON {
	j.res.t.Helper()

	got, ok := j.expect(path)
	if !ok {
		return j
	}
	want := normalize(j.res.t, item)
	var items []any
	switch got := got.(type) {
	case []any:
		items = got
	case map[string]any:
		for _, value := range got {
			items = append(items, value)
		}
	default:
		j.res.fail("want %s to be a list or object, but it's %s", j.where(path), encode(got))
		return j
	}
	if !slices.ContainsFunc(items, func(item any) bool { return reflect.DeepEqual(item, want) }) {
		j.res.fail("want %s to contain %s", j.where(path), encode(want))
	}

	return j
}

// Count checks that the list or object at the path has n items.
func (j *JSON) Count(path string, n int) *JSON {
	j.res.t.Helper()

	return j.count(path, n, n, fmt.Sprint(n))
}

// CountBetween checks that the list or object at the path has between least
// and most items, inclusive.
func (j *JSON) CountBetween(path string, least, most int) *JSON {
	j.res.t.Helper()

	return j.count(path, least, most, fmt.Sprintf("%d to %d", least, most))
}

func (j *JSON) count(path string, least, most int, want string) *JSON {
	j.res.t.Helper()

	if items, ok := j.items(path); ok && (len(items) < least || len(items) > most) {
		j.res.fail("want %s to have %s items, but it has %d", j.where(path), want, len(items))
	}

	return j
}

// Scope checks the list or object at the path with assert, whose paths
// start there. assert must check every key of the value, or call
// [JSON.Etc].
func (j *JSON) Scope(path string, assert func(j *JSON)) *JSON {
	j.res.t.Helper()

	if _, ok := j.items(path); ok {
		j.scope(join(j.path, path), assert)
	}

	return j
}

// First checks the first item of the list or object at the path with
// assert, as [JSON.Scope] does. An object's first item is the one whose key
// sorts first.
func (j *JSON) First(path string, assert func(j *JSON)) *JSON {
	j.res.t.Helper()

	items, ok := j.items(path)
	switch {
	case !ok:
	case len(items) == 0:
		j.res.fail("want %s to have an item, but it's empty", j.where(path))
	default:
		j.scope(join(join(j.path, path), items[0]), assert)
	}

	return j
}

// Each checks every item of the list or object at the path with assert, as
// [JSON.Scope] does. It fails when there are no items.
func (j *JSON) Each(path string, assert func(j *JSON)) *JSON {
	j.res.t.Helper()

	items, ok := j.items(path)
	if ok && len(items) == 0 {
		j.res.fail("want %s to have an item, but it's empty", j.where(path))
	}
	for _, item := range items {
		j.scope(join(join(j.path, path), item), assert)
	}

	return j
}

// Etc allows the keys of this value that the assertions don't check.
func (j *JSON) Etc() *JSON {
	j.etc = true

	return j
}

func (j *JSON) scope(path string, assert func(j *JSON)) {
	j.res.t.Helper()

	scoped := &JSON{res: j.res, value: j.value, name: j.name, path: path, seen: map[string]bool{}}
	assert(scoped)
	scoped.checkSeen()
}

// checkSeen fails when an assertion didn't check a key of the value, unless
// Etc allowed it.
func (j *JSON) checkSeen() {
	j.res.t.Helper()

	if j.etc {
		return
	}
	value, _ := at(j.value, j.path)
	all, _ := keys(value)
	var unchecked []string
	for _, key := range all {
		if !j.seen[key] {
			unchecked = append(unchecked, join(j.path, key))
		}
	}
	if len(unchecked) > 0 {
		j.res.fail("%s has keys that no assertion checks: %q. Check them, or call Etc() to allow them", j.where(""), unchecked)
	}
}

// get returns the value at the path, and marks the key it starts with as
// checked.
func (j *JSON) get(path string) (any, bool) {
	if key, _, _ := strings.Cut(path, "."); key != "" {
		j.seen[key] = true
	}

	return at(j.value, join(j.path, path))
}

func (j *JSON) expect(path string) (any, bool) {
	j.res.t.Helper()

	got, found := j.get(path)
	if !found {
		j.res.fail("want %s to have a value, but it has nothing there", j.where(path))
	}

	return got, found
}

// items returns the keys of the list or object at the path.
func (j *JSON) items(path string) ([]string, bool) {
	j.res.t.Helper()

	got, found := j.expect(path)
	if !found {
		return nil, false
	}
	items, ok := keys(got)
	if !ok {
		j.res.fail("want %s to be a list or object, but it's %s", j.where(path), encode(got))
	}

	return items, ok
}

// where names the value at the path for a failure message.
func (j *JSON) where(path string) string {
	if full := join(j.path, path); full != "" {
		return fmt.Sprintf("%q in %s", full, j.name)
	}

	return j.name
}
