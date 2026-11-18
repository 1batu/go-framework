package view

import (
	"context"
	"fmt"
	"html/template"
	"math"
	"reflect"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/date"
	"github.com/laravel/go-framework/numeric"
)

// defaultDateLayout is the layout date formats with when a view gives none,
// as in October 5, 2026.
const defaultDateLayout = "January 2, 2006"

// formatDate formats the time that comes last in args, with the layout and
// the location that may come before it.
func formatDate(args []any) (string, error) {
	if len(args) == 0 || len(args) > 3 {
		return "", fmt.Errorf("date takes a time, after an optional layout and location, as in {{date .CreatedAt}} or {{date \"Jan 2, 15:04\" .CreatedAt}}, but has %d arguments", len(args))
	}
	t, ok, err := timeOf(args[len(args)-1])
	if err != nil || !ok {
		return "", err
	}

	layout := defaultDateLayout
	options := args[:len(args)-1]
	if len(options) > 0 {
		if layout, ok = options[0].(string); !ok {
			return "", fmt.Errorf("the layout must be a string, such as \"Jan 2, 15:04\", not %T", options[0])
		}
	}
	if len(options) > 1 {
		name, _ := options[1].(string)
		location, err := time.LoadLocation(name)
		if err != nil {
			return "", fmt.Errorf("%v isn't a location, such as UTC or America/Chicago", options[1])
		}
		t = t.In(location)
	}

	return t.Format(layout), nil
}

// forHumans says how long ago, or until, a time is, or nothing for a nil
// time.
func forHumans(ctx context.Context, value any) (string, error) {
	t, ok, err := timeOf(value)
	if err != nil || !ok {
		return "", err
	}

	return date.ForHumans(ctx, t), nil
}

// timeOf returns the time a value holds, and false for a nil *time.Time,
// as a nullable column scans into.
func timeOf(value any) (time.Time, bool, error) {
	switch value := value.(type) {
	case time.Time:
		return value, true, nil
	case *time.Time:
		if value == nil {
			return time.Time{}, false, nil
		}

		return *value, true, nil
	case nil:
		return time.Time{}, false, nil
	}

	return time.Time{}, false, fmt.Errorf("a time.Time is needed, not %T", value)
}

// fallback returns value, or fallback when value is empty, as if judges it:
// nil, zero, an empty string, or an empty list. A value whose IsZero method
// reports true, such as a zero time.Time or numeric.Decimal, is empty too.
func fallback(fallback, value any) any {
	if truth, _ := template.IsTrue(value); !truth {
		return fallback
	}
	if zero, ok := value.(interface{ IsZero() bool }); ok && zero.IsZero() {
		return fallback
	}

	return value
}

// round rounds the number that comes last in args to the number of
// decimals that may come before it, or to none. Halves round away from
// zero. A numeric.Decimal rounds exactly, and keeps the decimals it rounds
// to, so 19.5 rounded to 2 decimals shows as 19.50.
func round(args ...any) (any, error) {
	if len(args) == 0 || len(args) > 2 {
		return nil, fmt.Errorf("round takes a number, after an optional number of decimals, but has %d arguments", len(args))
	}
	places := 0
	if len(args) == 2 {
		decimals := reflect.ValueOf(args[0])
		if !decimals.CanInt() {
			return nil, fmt.Errorf("the number of decimals must be an integer, not %T", args[0])
		}
		places = int(decimals.Int())
	}

	value := indirect(reflect.ValueOf(args[len(args)-1]))
	if value.IsValid() && value.Type() == decimalType {
		return value.Interface().(numeric.Decimal).Round(places), nil
	}
	n, ok := toFloat(value)
	if !ok {
		return nil, fmt.Errorf("round needs a number, not %T", args[len(args)-1])
	}

	scale := math.Pow10(places)

	return math.Round(n*scale) / scale, nil
}

// dump renders a value in Go syntax for debugging, in debug mode only, so
// a forgotten dump never shows in production.
func dump(ctx context.Context, value any) template.HTML {
	if !config.From(ctx).App.Debug {
		return ""
	}

	return template.HTML(`<pre class="dump">` + template.HTMLEscapeString(fmt.Sprintf("%#v", value)) + `</pre>`)
}

// caseOf returns a function that changes the case of the text a value
// displays as.
func caseOf(change func(string) string) func(any) string {
	return func(value any) string {
		return change(display(value))
	}
}

// toFloat returns a number's value as a float64.
func toFloat(v reflect.Value) (float64, bool) {
	switch {
	case v.CanInt():
		return float64(v.Int()), true
	case v.CanUint():
		return float64(v.Uint()), true
	case v.CanFloat():
		return v.Float(), true
	}

	return 0, false
}

// indirect follows pointers and interfaces to the value they hold, and
// returns the zero Value for nil.
func indirect(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}

	return v
}
