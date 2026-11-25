package db

import (
	"database/sql/driver"
	"encoding"
	"fmt"
	"reflect"
	"slices"
)

var (
	valuerType          = reflect.TypeFor[driver.Valuer]()
	textMarshalerType   = reflect.TypeFor[encoding.TextMarshaler]()
	textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()
)

// textual reports whether t binds as the text of its MarshalText method and
// scans through its UnmarshalText method, as uuid.UUID and netip.Addr do,
// because it has both.
// database/sql binds and scans strings, numbers, bools, and times itself,
// and a type with a Value or Scan method decides for itself, so those keep
// their own way.
func textual(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Bool, reflect.String, reflect.Float32, reflect.Float64,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return false
	}
	if t == timeType || t.Implements(valuerType) || reflect.PointerTo(t).Implements(scannerType) {
		return false
	}

	return t.Implements(textMarshalerType) && reflect.PointerTo(t).Implements(textUnmarshalerType)
}

// texts returns args with each value of a [textual] type replaced by its
// text, and a nil pointer to one by NULL.
func texts(args []any) ([]any, error) {
	var out []any
	for i, arg := range args {
		if arg == nil {
			continue
		}
		v := reflect.ValueOf(arg)
		t := v.Type()
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if !textual(t) {
			continue
		}
		if out == nil {
			out = slices.Clone(args)
		}
		if v.Kind() == reflect.Pointer {
			if v.IsNil() {
				out[i] = nil
				continue
			}
			v = v.Elem()
		}
		text, err := v.Interface().(encoding.TextMarshaler).MarshalText()
		if err != nil {
			return nil, err
		}
		out[i] = string(text)
	}
	if out == nil {
		return args, nil
	}

	return out, nil
}

// unmarshaling scans a column's text into a field of a [textual] type, or a
// pointer to one, which NULL sets to nil.
type unmarshaling struct {
	field reflect.Value
}

func (u unmarshaling) Scan(src any) error {
	var text []byte
	switch src := src.(type) {
	case nil:
		if u.field.Kind() != reflect.Pointer {
			return fmt.Errorf("db: the column is NULL, which a %s can't hold: declare the field as a *%[1]s", u.field.Type())
		}
		u.field.SetZero()
		return nil
	case string:
		text = []byte(src)
	case []byte:
		text = src
	default:
		return fmt.Errorf("db: a %s reads text, but the column holds a %T", u.field.Type(), src)
	}

	target := u.field
	if target.Kind() == reflect.Pointer {
		target.Set(reflect.New(target.Type().Elem()))
		target = target.Elem()
	}

	return target.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText(text)
}
