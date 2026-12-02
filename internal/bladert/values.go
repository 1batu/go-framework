package bladert

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/internal/bladeval"
	"go.laravel.com/view"
)

var contextType = reflect.TypeFor[context.Context]()

// display returns value as PHP's echo shows it.
func display(value any) string {
	if bladeval.IsNil(value) {
		return ""
	}
	switch v := value.(type) {
	case string:
		return v
	case bool:
		if v {
			return "1"
		}

		return ""
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)
	case fmt.Stringer:
		return v.String()
	}

	return fmt.Sprint(value)
}

// number returns value as a number, and reports whether it is one: an
// integer, a float, or a numeric string.
func number(value any) (i int64, f float64, isFloat, ok bool) {
	if bladeval.IsNil(value) {
		return 0, 0, false, false
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int(), float64(rv.Int()), false, true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int64(rv.Uint()), float64(rv.Uint()), false, true
	case reflect.Float32, reflect.Float64:
		return int64(rv.Float()), rv.Float(), true, true
	case reflect.String:
		s := strings.TrimSpace(rv.String())
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n, float64(n), false, true
		}
		if n, err := strconv.ParseFloat(s, 64); err == nil {
			return int64(n), n, true, true
		}
	case reflect.Bool:
		if rv.Bool() {
			return 1, 1, false, true
		}

		return 0, 0, false, true
	}

	return 0, 0, false, false
}

func isNumeric(value any) bool {
	rv := reflect.ValueOf(value)
	if !rv.IsValid() {
		return false
	}
	switch rv.Kind() {
	case reflect.Bool:
		return false
	}
	_, _, _, ok := number(value)

	return ok
}

// equal reports whether a == b, as PHP compares loosely.
func equal(a, b any) bool {
	switch {
	case bladeval.IsNil(a) || bladeval.IsNil(b):
		return bladeval.IsNil(a) && bladeval.IsNil(b) || !bladeval.Truthy(a) && !bladeval.Truthy(b) && !isNumericString(a) && !isNumericString(b)
	case isBool(a) || isBool(b):
		return bladeval.Truthy(a) == bladeval.Truthy(b)
	case isNumeric(a) && isNumeric(b):
		_, fa, _, _ := number(a)
		_, fb, _, _ := number(b)

		return fa == fb
	}
	if ta, ok := a.(time.Time); ok {
		if tb, ok := b.(time.Time); ok {
			return ta.Equal(tb)
		}
	}
	if stringKind(a) || stringKind(b) {
		return display(a) == display(b)
	}

	return reflect.DeepEqual(a, b)
}

func isBool(value any) bool {
	return reflect.ValueOf(value).Kind() == reflect.Bool
}

func stringKind(value any) bool {
	return reflect.ValueOf(value).Kind() == reflect.String
}

func isNumericString(value any) bool {
	return stringKind(value) && isNumeric(value)
}

// same reports whether a === b: equal values of the same kind.
func same(a, b any) bool {
	if bladeval.IsNil(a) || bladeval.IsNil(b) {
		return bladeval.IsNil(a) && bladeval.IsNil(b)
	}
	ka, kb := kindFamily(a), kindFamily(b)
	if ka != kb {
		return false
	}
	switch ka {
	case "int", "float":
		_, fa, _, _ := number(a)
		_, fb, _, _ := number(b)

		return fa == fb
	case "string":
		return reflect.ValueOf(a).String() == reflect.ValueOf(b).String()
	}

	return reflect.DeepEqual(a, b)
}

func kindFamily(value any) string {
	switch reflect.ValueOf(value).Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "int"
	case reflect.Float32, reflect.Float64:
		return "float"
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "bool"
	}

	return fmt.Sprintf("%T", value)
}

// compare returns -1, 0, or 1, as PHP's <=> does.
func compare(a, b any) int {
	if ta, ok := a.(time.Time); ok {
		if tb, ok := b.(time.Time); ok {
			return ta.Compare(tb)
		}
	}
	if isNumeric(a) && isNumeric(b) || bladeval.IsNil(a) || bladeval.IsNil(b) || isBool(a) || isBool(b) {
		_, fa, _, _ := number(a)
		_, fb, _, _ := number(b)

		return cmp.Compare(fa, fb)
	}

	return strings.Compare(display(a), display(b))
}

// arithmetic applies op to two numbers, keeping integers when both are.
func arithmetic(op string, a, b any) (any, error) {
	ia, fa, floatA, okA := number(orZero(a))
	ib, fb, floatB, okB := number(orZero(b))
	if !okA || !okB {
		return nil, fmt.Errorf("%s needs numbers, not %T and %T", op, a, b)
	}
	floats := floatA || floatB
	switch op {
	case "+":
		if floats {
			return fa + fb, nil
		}

		return ia + ib, nil
	case "-":
		if floats {
			return fa - fb, nil
		}

		return ia - ib, nil
	case "*":
		if floats {
			return fa * fb, nil
		}

		return ia * ib, nil
	case "/":
		if fb == 0 {
			return nil, fmt.Errorf("division by zero")
		}
		if !floats && ia%ib == 0 {
			return ia / ib, nil
		}

		return fa / fb, nil
	case "%":
		if ib == 0 {
			return nil, fmt.Errorf("modulo by zero")
		}

		return ia % ib, nil
	case "**":
		result := math.Pow(fa, fb)
		if !floats && fb >= 0 && result <= math.MaxInt64 {
			return int64(result), nil
		}

		return result, nil
	}

	return nil, fmt.Errorf("unknown operator %s", op)
}

func orZero(value any) any {
	if bladeval.IsNil(value) {
		return 0
	}

	return value
}

// A Loop is the $loop variable of a @foreach.
type Loop struct {
	Index     int
	Iteration int
	Remaining int
	Count     int
	First     bool
	Last      bool
	Even      bool
	Odd       bool
	Depth     int
	Parent    *Loop
	Key       any
	Value     any
}

// loop returns the $loop of each item of a list, map, or Blade array.
func loop(items any, parent *Loop) ([]*Loop, error) {
	pairs, err := iterate(items)
	if err != nil {
		return nil, err
	}
	depth := 1
	if parent != nil {
		depth = parent.Depth + 1
	}
	loops := make([]*Loop, len(pairs))
	for i, pair := range pairs {
		loops[i] = &Loop{
			Index: i, Iteration: i + 1, Remaining: len(pairs) - i - 1, Count: len(pairs),
			First: i == 0, Last: i == len(pairs)-1, Even: (i+1)%2 == 0, Odd: (i+1)%2 == 1,
			Depth: depth, Parent: parent, Key: pair.Key, Value: pair.Value,
		}
	}

	return loops, nil
}

func iterate(items any) ([]bladeval.Pair, error) {
	if bladeval.IsNil(items) {
		return nil, nil
	}
	if a, ok := items.(view.Attributes); ok {
		return a.Pairs(), nil
	}
	rv := reflect.ValueOf(items)
	if rv.Kind() == reflect.Func {
		return iterateSeq(rv)
	}
	if rv.Kind() >= reflect.Int && rv.Kind() <= reflect.Uint64 {
		n := int(rv.Convert(reflect.TypeFor[int64]()).Int())
		pairs := make([]bladeval.Pair, max(n, 0))
		for i := range pairs {
			pairs[i] = bladeval.Pair{Key: i, Value: i}
		}

		return pairs, nil
	}
	pairs, err := bladeval.Pairs(items)
	if err != nil {
		return nil, fmt.Errorf("@foreach can't loop over %T", items)
	}

	return pairs, nil
}

// iterateSeq collects an iter.Seq or iter.Seq2.
func iterateSeq(fn reflect.Value) ([]bladeval.Pair, error) {
	t := fn.Type()
	if t.NumIn() != 1 || t.In(0).Kind() != reflect.Func || t.In(0).NumIn() < 1 || t.In(0).NumIn() > 2 {
		return nil, fmt.Errorf("@foreach can't loop over a %s", t)
	}
	var pairs []bladeval.Pair
	yield := reflect.MakeFunc(t.In(0), func(args []reflect.Value) []reflect.Value {
		if len(args) == 1 {
			pairs = append(pairs, bladeval.Pair{Key: len(pairs), Value: args[0].Interface()})
		} else {
			pairs = append(pairs, bladeval.Pair{Key: args[0].Interface(), Value: args[1].Interface()})
		}

		return []reflect.Value{reflect.ValueOf(true)}
	})
	fn.Call([]reflect.Value{yield})

	return pairs, nil
}

// forRange returns the counter's values of a @for loop.
func forRange(from, to, step any, op string) ([]any, error) {
	_, f, floatFrom, ok1 := number(from)
	_, t, floatTo, ok2 := number(to)
	_, s, floatStep, ok3 := number(step)
	if !ok1 || !ok2 || !ok3 {
		return nil, fmt.Errorf("@for needs numbers")
	}
	if s == 0 {
		return nil, fmt.Errorf("@for's step can't be zero")
	}
	floats := floatFrom || floatTo || floatStep
	var values []any
	for i := f; ; i += s {
		inRange := map[string]bool{"<": i < t, "<=": i <= t, ">": i > t, ">=": i >= t}[op]
		if !inRange {
			return values, nil
		}
		if len(values) > 1_000_000 {
			return nil, fmt.Errorf("@for runs more than a million times")
		}
		if floats {
			values = append(values, i)
		} else {
			values = append(values, int64(i))
		}
	}
}

// get returns a field, map key, or no-argument method of obj, or nil when
// obj is nil or has none.
func get(obj any, name string) any {
	v, ok := lookup(reflect.ValueOf(obj), name)
	if !ok {
		return nil
	}

	return v.Interface()
}

func lookup(v reflect.Value, name string) (reflect.Value, bool) {
	if !v.IsValid() {
		return reflect.Value{}, false
	}
	if a, ok := v.Interface().(*bladeval.Array); ok && a != nil {
		value, ok := a.Get(name)
		if !ok {
			value, ok = a.Get(strings.ToLower(name[:1]) + name[1:])
		}

		return reflect.ValueOf(value), ok && value != nil
	}
	if m := v.MethodByName(name); m.IsValid() && m.Type().NumIn() == 0 && m.Type().NumOut() > 0 {
		return m.Call(nil)[0], true
	}
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return reflect.Value{}, false
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Struct:
		if f := v.FieldByName(name); f.IsValid() && f.CanInterface() {
			return f, true
		}
		if v.CanAddr() {
			if m := v.Addr().MethodByName(name); m.IsValid() && m.Type().NumIn() == 0 && m.Type().NumOut() > 0 {
				return m.Call(nil)[0], true
			}
		}
	case reflect.Map:
		if v.Type().Key().Kind() == reflect.String {
			if value := v.MapIndex(reflect.ValueOf(name).Convert(v.Type().Key())); value.IsValid() {
				return value, true
			}
		}
	}

	return reflect.Value{}, false
}

// index returns obj[key], or nil when obj has no such key.
func index(obj, key any) (any, error) {
	if bladeval.IsNil(obj) {
		return nil, nil
	}
	switch o := obj.(type) {
	case *bladeval.Array:
		if value, ok := o.Get(key); ok {
			return value, nil
		}
		if s, ok := key.(string); ok {
			if i, err := strconv.Atoi(s); err == nil {
				value, _ := o.Get(i)
				return value, nil
			}
		}

		return nil, nil
	case view.Attributes:
		return o.Get(display(key)), nil
	}
	v := reflect.ValueOf(obj)
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil, nil
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Map:
		k := reflect.ValueOf(key)
		if !k.IsValid() {
			return nil, nil
		}
		if !k.Type().AssignableTo(v.Type().Key()) {
			if !k.Type().ConvertibleTo(v.Type().Key()) || k.Kind() != v.Type().Key().Kind() && v.Type().Key().Kind() == reflect.String {
				if v.Type().Key().Kind() != reflect.String {
					return nil, fmt.Errorf("can't index a %s with %T", v.Type(), key)
				}
				k = reflect.ValueOf(display(key))
			}
			k = k.Convert(v.Type().Key())
		}
		if value := v.MapIndex(k); value.IsValid() {
			return value.Interface(), nil
		}

		return nil, nil
	case reflect.Slice, reflect.Array, reflect.String:
		i, _, _, ok := number(key)
		if !ok {
			return nil, fmt.Errorf("a list's index must be a number, not %T", key)
		}
		if i < 0 || int(i) >= v.Len() {
			return nil, nil
		}
		if v.Kind() == reflect.String {
			return string(v.String()[i]), nil
		}

		return v.Index(int(i)).Interface(), nil
	case reflect.Struct:
		return get(v.Interface(), bladeval.ExportName(display(key))), nil
	}

	return nil, fmt.Errorf("can't index a %T", obj)
}

// convert converts value to t, parsing strings as a component's attributes
// need.
func convert(value any, t reflect.Type) (reflect.Value, error) {
	if bladeval.IsNil(value) {
		return reflect.Zero(t), nil
	}
	v := reflect.ValueOf(value)
	if v.Type().AssignableTo(t) {
		return v, nil
	}
	if a, ok := value.(*bladeval.Array); ok {
		switch t.Kind() {
		case reflect.Map:
			return convert(a.Map(), t)
		case reflect.Slice:
			return convert(a.Values(), t)
		}
	}
	if s, ok := value.(string); ok {
		switch t.Kind() {
		case reflect.Bool:
			b := s == "" || s == "true" || s == "1"
			return reflect.ValueOf(b).Convert(t), nil
		case reflect.Int64:
			if t == reflect.TypeFor[time.Duration]() {
				d, err := time.ParseDuration(s)
				if err != nil {
					return reflect.Value{}, err
				}

				return reflect.ValueOf(d), nil
			}
		}
	}
	if isNumeric(value) {
		i, f, _, _ := number(value)
		switch t.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return reflect.ValueOf(i).Convert(t), nil
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			return reflect.ValueOf(uint64(i)).Convert(t), nil
		case reflect.Float32, reflect.Float64:
			return reflect.ValueOf(f).Convert(t), nil
		}
	}
	if t.Kind() == reflect.String {
		return reflect.ValueOf(display(value)).Convert(t), nil
	}
	if t.Kind() == reflect.Slice && v.Kind() == reflect.Slice {
		out := reflect.MakeSlice(t, v.Len(), v.Len())
		for i := range v.Len() {
			item, err := convert(v.Index(i).Interface(), t.Elem())
			if err != nil {
				return reflect.Value{}, err
			}
			out.Index(i).Set(item)
		}

		return out, nil
	}
	if v.Type().ConvertibleTo(t) && v.Kind() == t.Kind() {
		return v.Convert(t), nil
	}

	return reflect.Value{}, fmt.Errorf("needs a %s, not a %T", t, value)
}

// callValue calls fn with args, giving it ctx first when it takes a
// context.Context that args don't, and returns its result and error.
func callValue(ctx context.Context, fn reflect.Value, args []any) (any, error) {
	t := fn.Type()
	var in []reflect.Value
	if t.NumIn() > 0 && t.In(0) == contextType && (len(args) == 0 || !isContext(args[0])) {
		in = append(in, reflect.ValueOf(ctx))
	}
	for _, arg := range args {
		i := len(in)
		var target reflect.Type
		switch {
		case t.IsVariadic() && i >= t.NumIn()-1:
			target = t.In(t.NumIn() - 1).Elem()
		case i < t.NumIn():
			target = t.In(i)
		default:
			return nil, fmt.Errorf("takes %d arguments, not %d", t.NumIn(), len(args))
		}
		v, err := convert(arg, target)
		if err != nil {
			return nil, fmt.Errorf("argument %d %v", i+1, err)
		}
		in = append(in, v)
	}
	minimum := t.NumIn()
	if t.IsVariadic() {
		minimum--
	}
	if len(in) < minimum {
		return nil, fmt.Errorf("takes %d arguments, not %d", minimum, len(args))
	}
	out := fn.Call(in)
	switch len(out) {
	case 0:
		return nil, nil
	case 1:
		if t.Out(0) == reflect.TypeFor[error]() {
			err, _ := out[0].Interface().(error)

			return nil, err
		}

		return out[0].Interface(), nil
	default:
		err, _ := out[len(out)-1].Interface().(error)

		return out[0].Interface(), err
	}
}

func isContext(value any) bool {
	_, ok := value.(context.Context)

	return ok
}

// method calls obj's method name, or a PHP collection method on a list.
func method(ctx context.Context, obj any, name string, args []any) (any, error) {
	if bladeval.IsNil(obj) {
		return nil, fmt.Errorf("can't call %s on nil", name)
	}
	v := reflect.ValueOf(obj)
	m := v.MethodByName(name)
	if !m.IsValid() && v.Kind() != reflect.Pointer {
		p := reflect.New(v.Type())
		p.Elem().Set(v)
		m = p.MethodByName(name)
	}
	if m.IsValid() {
		result, err := callValue(ctx, m, args)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}

		return result, nil
	}
	if result, ok, err := collectionMethod(obj, name, args); ok {
		return result, err
	}

	return nil, fmt.Errorf("%T has no method %s", obj, name)
}

// collectionMethod calls the Laravel collection methods that views use on
// lists and maps.
func collectionMethod(obj any, name string, args []any) (any, bool, error) {
	pairs, err := iterate(obj)
	if err != nil {
		return nil, false, nil
	}
	values := make([]any, len(pairs))
	for i, p := range pairs {
		values[i] = p.Value
	}
	switch name {
	case "Count":
		return len(pairs), true, nil
	case "IsEmpty":
		return len(pairs) == 0, true, nil
	case "IsNotEmpty":
		return len(pairs) > 0, true, nil
	case "First":
		if len(values) == 0 {
			return nil, true, nil
		}

		return values[0], true, nil
	case "Last":
		if len(values) == 0 {
			return nil, true, nil
		}

		return values[len(values)-1], true, nil
	case "Keys":
		keys := make([]any, len(pairs))
		for i, p := range pairs {
			keys[i] = p.Key
		}

		return keys, true, nil
	case "Values", "All", "ToArray":
		return values, true, nil
	case "Contains":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("contains takes one value")
		}

		return slices.ContainsFunc(values, func(v any) bool { return equal(v, args[0]) }), true, nil
	case "Implode", "Join":
		if len(args) == 0 {
			return nil, true, fmt.Errorf("%s takes a separator", strings.ToLower(name))
		}
		parts := make([]string, len(values))
		for i, v := range values {
			parts[i] = display(v)
		}

		return strings.Join(parts, display(args[0])), true, nil
	case "Pluck":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("pluck takes a field's name")
		}
		plucked := make([]any, len(values))
		for i, v := range values {
			plucked[i] = get(v, bladeval.ExportName(display(args[0])))
		}

		return plucked, true, nil
	case "Sum":
		var total any = int64(0)
		for _, v := range values {
			if len(args) == 1 {
				v = get(v, bladeval.ExportName(display(args[0])))
			}
			if total, err = arithmetic("+", total, v); err != nil {
				return nil, true, err
			}
		}

		return total, true, nil
	}

	return nil, false, nil
}

// toMap returns the fields of a struct, or the entries of a map or Blade
// array, by name.
func toMap(value any) (map[string]any, error) {
	m := map[string]any{}
	if bladeval.IsNil(value) {
		return m, nil
	}
	v := reflect.ValueOf(value)
	for v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	if v.Kind() == reflect.Struct {
		for _, f := range reflect.VisibleFields(v.Type()) {
			if f.IsExported() && !f.Anonymous {
				m[f.Name] = v.FieldByIndex(f.Index).Interface()
			}
		}

		return m, nil
	}

	return bladeval.StringMap(value)
}

func ucfirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}

	return string(unicode.ToUpper(r)) + s[size:]
}

func lcfirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}

	return string(unicode.ToLower(r)) + s[size:]
}

func toJSON(value any) (string, error) {
	if a, ok := value.(*bladeval.Array); ok {
		if slices.ContainsFunc(a.Keys(), func(k any) bool { return !bladeval.IsPositional(k) }) {
			value = a.Map()
		} else {
			value = a.Values()
		}
	}
	encoded, err := json.Marshal(value)

	return string(encoded), err
}

func numberFormat(value any, args ...any) (string, error) {
	_, f, _, ok := number(value)
	if !ok {
		return "", fmt.Errorf("number_format needs a number, not %T", value)
	}
	decimals, point, thousands := 0, ".", ","
	if len(args) > 0 {
		d, _, _, _ := number(args[0])
		decimals = int(d)
	}
	if len(args) > 1 {
		point = display(args[1])
	}
	if len(args) > 2 {
		thousands = display(args[2])
	}
	formatted := strconv.FormatFloat(math.Abs(f), 'f', decimals, 64)
	whole, fraction, _ := strings.Cut(formatted, ".")
	var b strings.Builder
	for i, digit := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteString(thousands)
		}
		b.WriteRune(digit)
	}
	result := b.String()
	if fraction != "" {
		result += point + fraction
	}
	if f < 0 && strings.Trim(result, "0.,") != "" {
		result = "-" + result
	}

	return result, nil
}

// styles returns the declarations of a list, or of a map or Blade array
// whose keys are declarations that apply when their values are true.
func styles(value any) (string, error) {
	pairs, err := bladeval.Pairs(value)
	if err != nil {
		return "", err
	}
	var list []string
	for _, p := range pairs {
		declaration := display(p.Value)
		if !bladeval.IsPositional(p.Key) {
			if !bladeval.Truthy(p.Value) {
				continue
			}
			declaration = bladeval.KeyString(p.Key)
		}
		list = append(list, strings.TrimSuffix(strings.TrimSpace(declaration), ";")+";")
	}

	return strings.Join(list, " "), nil
}
