package web

import (
	"cmp"
	"encoding"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/laravel/go-framework/validation"
)

// Bind decodes the request's input into the struct that dst points to. It
// reads the same input as [Request.All], so one struct serves JSON, forms,
// and query strings. Fields are matched by their json tag:
//
//	var form struct {
//		Name   string    `json:"name"`
//		Age    int       `json:"age"`
//		Avatar *web.Upload `json:"avatar"`
//	}
//	if err := r.Bind(&form); err != nil {
//		return web.Fail(err)
//	}
//
// A missing field keeps its zero value. A value of the wrong type is an
// [InputError], which responds with a 422 that names the field.
func (r *Request) Bind(dst any) error {
	return r.check("", dst, validation.Validator{})
}

type binder struct {
	files    map[string][]*Upload
	problems map[string][]string
	label    func(path string) string
}

var (
	fileType        = reflect.TypeFor[*Upload]()
	filesType       = reflect.TypeFor[[]*Upload]()
	textUnmarshaler = reflect.TypeFor[encoding.TextUnmarshaler]()
)

func (b *binder) fail(path, rule string) {
	attribute := b.label(path)
	b.problems[path] = append(b.problems[path], fmt.Sprintf("The %s field %s.", attribute, rule))
}

func (b *binder) decode(target reflect.Value, value any, path string) {
	files := b.files[path]
	switch target.Type() {
	case fileType, filesType:
		switch {
		case len(files) == 0 && value != nil:
			b.fail(path, "must be a file")
		case target.Type() == filesType:
			target.Set(reflect.ValueOf(files))
		case len(files) > 0:
			target.Set(reflect.ValueOf(files[0]))
		}
		return
	}

	// A file where a value belongs fails the type checks below.
	if value == nil && len(files) > 0 {
		value = files[0]
	}

	if value == nil {
		if target.Kind() == reflect.Struct {
			b.decodeStruct(target, nil, path)
		}
		return
	}

	if text, ok := value.(string); ok && target.CanAddr() && target.Addr().Type().Implements(textUnmarshaler) {
		if err := target.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(text)); err != nil {
			b.fail(path, "is invalid")
		}
		return
	}

	switch target.Kind() {
	case reflect.Pointer:
		target.Set(reflect.New(target.Type().Elem()))
		b.decode(target.Elem(), value, path)
	case reflect.Interface:
		if target.NumMethod() == 0 {
			target.Set(reflect.ValueOf(value))
		}
	case reflect.String:
		if text, ok := value.(string); ok {
			target.SetString(text)
		} else {
			b.fail(path, "must be a string")
		}
	case reflect.Bool:
		if truth, ok := truth(value); ok {
			target.SetBool(truth)
		} else {
			b.fail(path, "must be true or false")
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		number, ok := integer(value)
		if ok && !target.OverflowInt(number) {
			target.SetInt(number)
		} else {
			b.fail(path, "must be an integer")
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		number, ok := integer(value)
		if ok && number >= 0 && !target.OverflowUint(uint64(number)) {
			target.SetUint(uint64(number))
		} else {
			b.fail(path, "must be a positive integer")
		}
	case reflect.Float32, reflect.Float64:
		if number, ok := float(value); ok && !target.OverflowFloat(number) {
			target.SetFloat(number)
		} else {
			b.fail(path, "must be a number")
		}
	case reflect.Struct:
		if fields, ok := value.(map[string]any); ok {
			b.decodeStruct(target, fields, path)
		} else {
			b.fail(path, "must be an object")
		}
	case reflect.Slice:
		keys, items, ok := list(value)
		if !ok {
			b.fail(path, "must be a list")
			return
		}
		target.Set(reflect.MakeSlice(target.Type(), len(items), len(items)))
		for i, item := range items {
			b.decode(target.Index(i), item, join(path, keys[i]))
		}
	case reflect.Map:
		fields, ok := value.(map[string]any)
		if !ok || target.Type().Key().Kind() != reflect.String {
			b.fail(path, "must be an object")
			return
		}
		target.Set(reflect.MakeMapWithSize(target.Type(), len(fields)))
		for key, item := range fields {
			element := reflect.New(target.Type().Elem()).Elem()
			b.decode(element, item, join(path, key))
			target.SetMapIndex(reflect.ValueOf(key).Convert(target.Type().Key()), element)
		}
	}
}

func (b *binder) decodeStruct(target reflect.Value, fields map[string]any, path string) {
	for i := range target.NumField() {
		field := target.Type().Field(i)
		if !field.IsExported() {
			continue
		}

		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		switch {
		case name == "-":
			continue
		case name == "" && field.Anonymous:
			// An embedded struct's fields belong to the struct around it.
			b.decode(target.Field(i), fieldsOrNil(fields), path)
			continue
		case name == "":
			name = field.Name
		}

		b.decode(target.Field(i), fields[name], join(path, name))
	}
}

func fieldsOrNil(fields map[string]any) any {
	if fields == nil {
		return nil
	}

	return fields
}

func join(path, key string) string {
	if path == "" {
		return key
	}

	return path + "." + key
}

func truth(value any) (truth, ok bool) {
	switch value := value.(type) {
	case bool:
		return value, true
	case float64:
		return value == 1, value == 0 || value == 1
	case string:
		switch strings.ToLower(value) {
		case "1", "true", "on", "yes":
			return true, true
		case "0", "false", "off", "no", "":
			return false, true
		}
	}

	return false, false
}

func integer(value any) (int64, bool) {
	switch value := value.(type) {
	case float64:
		return int64(value), value == float64(int64(value))
	case string:
		number, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		return number, err == nil
	}

	return 0, false
}

func float(value any) (float64, bool) {
	switch value := value.(type) {
	case float64:
		return value, true
	case string:
		// JSON has no NaN or Infinity, so a response that held one would
		// fail to encode.
		number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		return number, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
	}

	return 0, false
}

// list returns value as a list, with the key of each item in the input. A
// form sends items[0], items[1] as a map keyed by index, which is a list in
// everything but shape, and its keys name the rows the form has.
func list(value any) (keys []string, items []any, ok bool) {
	switch value := value.(type) {
	case []any:
		for i := range value {
			keys = append(keys, strconv.Itoa(i))
		}
		return keys, value, true
	case map[string]any:
		indexes := map[string]int{}
		for key := range value {
			index, err := strconv.Atoi(key)
			if err != nil {
				return nil, nil, false
			}
			keys, indexes[key] = append(keys, key), index
		}
		slices.SortFunc(keys, func(a, b string) int { return cmp.Compare(indexes[a], indexes[b]) })

		for _, key := range keys {
			items = append(items, value[key])
		}
		return keys, items, true
	}

	return nil, nil, false
}
