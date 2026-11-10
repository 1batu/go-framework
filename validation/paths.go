package validation

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// A part is one segment of a field's place among the struct's fields: a
// field's index, a list item's index, or a map key.
type part struct {
	number int
	text   string
	isText bool
}

// walk follows path through a type. It returns the type at the end, nil
// when it's unknown, as below an interface; the place of each segment; and
// whether the type has the path at all. A * segment stands for any index or
// key.
func walk(t reflect.Type, path string) (reflect.Type, []part, bool) {
	var key []part
	for segment := range strings.SplitSeq(path, ".") {
		if t == nil {
			key = append(key, part{text: segment, isText: true})
			continue
		}
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}

		switch t.Kind() {
		case reflect.Struct:
			field, ok := fieldNamed(t, segment)
			if !ok {
				return nil, key, false
			}
			for _, index := range field.Index {
				key = append(key, part{number: index})
			}
			t = field.Type
		case reflect.Slice, reflect.Array:
			index, err := strconv.Atoi(segment)
			if segment != "*" && (err != nil || index < 0) {
				return nil, key, false
			}
			key = append(key, part{number: index})
			t = t.Elem()
		case reflect.Map:
			if t.Key().Kind() != reflect.String {
				return nil, key, false
			}
			key = append(key, part{text: segment, isText: true})
			t = t.Elem()
		case reflect.Interface:
			key = append(key, part{text: segment, isText: true})
			t = nil
		default:
			return nil, key, false
		}
	}

	return t, key, true
}

// fieldNamed finds the struct field that input names, by its json tag as
// Bind matches it. The fields of an embedded struct without a tag belong to
// the struct around it. The field's Index leads to it from t.
func fieldNamed(t reflect.Type, name string) (reflect.StructField, bool) {
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}

		tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		switch {
		case tag == "-":
			continue
		case tag == "" && field.Anonymous:
			embedded := field.Type
			for embedded.Kind() == reflect.Pointer {
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct {
				if inner, ok := fieldNamed(embedded, name); ok {
					inner.Index = append([]int{i}, inner.Index...)
					return inner, true
				}
			}
			continue
		case tag == "":
			tag = field.Name
		}

		if tag == name {
			field.Index = []int{i}
			return field, true
		}
	}

	return reflect.StructField{}, false
}

func compareKeys(a, b []part) int {
	for i := range min(len(a), len(b)) {
		x, y := a[i], b[i]
		switch {
		case x.isText != y.isText:
			if x.isText {
				return 1
			}
			return -1
		case x.isText:
			if c := strings.Compare(x.text, y.text); c != 0 {
				return c
			}
		default:
			if c := cmp.Compare(x.number, y.number); c != 0 {
				return c
			}
		}
	}

	return cmp.Compare(len(a), len(b))
}

// A match is a field that a pattern names in the input.
type match struct {
	path    string
	value   any
	present bool
	// stars are the segments the pattern's wildcards stood for.
	stars []string
}

// expand returns the fields that pattern names in data. A * stands for each
// item of a list or map, so items.*.sku names items.0.sku, items.1.sku, and
// so on, and nothing when there are no items.
func expand(data map[string]any, pattern string) []match {
	segments := strings.Split(pattern, ".")

	var found []match
	var visit func(node any, present bool, depth int, path, stars []string)
	visit = func(node any, present bool, depth int, path, stars []string) {
		if depth == len(segments) {
			found = append(found, match{strings.Join(path, "."), node, present, stars})
			return
		}

		segment := segments[depth]
		if segment != "*" {
			child, ok := childOf(node, segment)
			visit(child, present && ok, depth+1, append(path[:len(path):len(path)], segment), stars)
			return
		}
		for _, key := range keysOf(node) {
			child, _ := childOf(node, key)
			visit(child, true, depth+1, append(path[:len(path):len(path)], key), append(stars[:len(stars):len(stars)], key))
		}
	}
	visit(data, true, 0, nil, nil)

	return found
}

// lookup returns the value at path in data and whether it's there.
func lookup(data map[string]any, path string) (any, bool) {
	var node any = data
	for segment := range strings.SplitSeq(path, ".") {
		child, ok := childOf(node, segment)
		if !ok {
			return nil, false
		}
		node = child
	}

	return node, true
}

func childOf(node any, key string) (any, bool) {
	switch node := node.(type) {
	case map[string]any:
		child, ok := node[key]
		return child, ok
	case []any:
		index, err := strconv.Atoi(key)
		if err != nil || index < 0 || index >= len(node) {
			return nil, false
		}
		return node[index], true
	}

	return nil, false
}

// keysOf returns the keys of a list or map, numbers in numeric order first.
func keysOf(node any) []string {
	switch node := node.(type) {
	case map[string]any:
		return slices.SortedFunc(maps.Keys(node), func(a, b string) int {
			x, xErr := strconv.Atoi(a)
			y, yErr := strconv.Atoi(b)
			if xErr == nil && yErr == nil {
				return cmp.Compare(x, y)
			}
			if (xErr == nil) != (yErr == nil) {
				if xErr == nil {
					return -1
				}
				return 1
			}
			return strings.Compare(a, b)
		})
	case []any:
		keys := make([]string, len(node))
		for i := range node {
			keys[i] = strconv.Itoa(i)
		}
		return keys
	}

	return nil
}
