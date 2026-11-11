package rule

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/laravel/go-framework/validation"
)

var (
	// Numeric passes a number, or text that holds one, for a field of type
	// any or string.
	Numeric validation.Rule = check{name: "numeric", passes: func(f validation.Field) bool {
		_, ok := f.Number()
		return ok
	}}
	// Integer passes a whole number that fits an int64, or text that holds
	// one without leading zeros, as Laravel's does: 42 and "-7" pass, and
	// "042" fails.
	Integer validation.Rule = check{name: "integer", passes: func(f validation.Field) bool {
		switch value := f.Value.(type) {
		case int64:
			return true
		case float64:
			return value == math.Trunc(value) && value >= math.MinInt64 && value < math.MaxInt64
		case string:
			text := strings.TrimSpace(value)
			_, err := strconv.ParseInt(text, 10, 64)
			digits := strings.TrimLeft(text, "+-")
			return err == nil && (digits == "0" || !strings.HasPrefix(digits, "0"))
		}
		return false
	}}
	// Boolean passes true, false, 1, 0, "1", and "0".
	Boolean validation.Rule = check{name: "boolean", passes: func(f validation.Field) bool {
		return f.Value != nil && slices.Contains([]string{"true", "false", "1", "0"}, f.String())
	}}
	// List passes a list whose keys run 0, 1, 2, and so on.
	List validation.Rule = check{name: "list", passes: func(f validation.Field) bool {
		switch value := f.Value.(type) {
		case []any:
			return true
		case map[string]any:
			for i := range len(value) {
				if _, ok := value[strconv.Itoa(i)]; !ok {
					return false
				}
			}
			return true
		}
		return false
	}}
	// Distinct fails a list item that another item of the same list
	// repeats, as in "tags.*": {rule.Distinct}.
	Distinct validation.Rule = check{name: "distinct", passes: func(f validation.Field) bool {
		return !f.Repeated()
	}}
)

// Min passes a size of at least n: n characters of text, a number of at
// least n, n items, or n kilobytes.
func Min[T Number](n T) validation.Rule {
	limit := float64(n)

	return sized("min", map[string]string{"min": format(limit)}, func(size float64) bool { return size >= limit })
}

// Max passes a size of at most n: n characters of text, a number of at most
// n, n items, or n kilobytes.
func Max[T Number](n T) validation.Rule {
	limit := float64(n)

	return sized("max", map[string]string{"max": format(limit)}, func(size float64) bool { return size <= limit })
}

// Between passes a size from min to max, inclusive.
func Between[T Number](min, max T) validation.Rule {
	low, high := float64(min), float64(max)

	return sized("between", map[string]string{"min": format(low), "max": format(high)}, func(size float64) bool {
		return size >= low && size <= high
	})
}

// Size passes a size of exactly n.
func Size[T Number](n T) validation.Rule {
	want := float64(n)

	return sized("size", map[string]string{"size": format(want)}, func(size float64) bool { return size == want })
}

// GT passes a size greater than another field's, which must be of the
// same kind.
func GT(other string) validation.Rule {
	return compared("gt", other, func(size, limit float64) bool { return size > limit })
}

// GTE passes a size greater than or equal to another field's.
func GTE(other string) validation.Rule {
	return compared("gte", other, func(size, limit float64) bool { return size >= limit })
}

// LT passes a size less than another field's.
func LT(other string) validation.Rule {
	return compared("lt", other, func(size, limit float64) bool { return size < limit })
}

// LTE passes a size less than or equal to another field's.
func LTE(other string) validation.Rule {
	return compared("lte", other, func(size, limit float64) bool { return size <= limit })
}

var decimalPlaces = regexp.MustCompile(`^[+-]?\d*\.?(\d*)$`)

// Decimal passes a number with from min to max decimal places, so
// Decimal(2, 2) passes 9.99 and fails 9.9.
func Decimal(min, max int) validation.Rule {
	places := strconv.Itoa(min)
	if max != min {
		places += "-" + strconv.Itoa(max)
	}

	return check{
		name: "decimal",
		passes: func(f validation.Field) bool {
			if _, ok := f.Number(); !ok {
				return false
			}
			match := decimalPlaces.FindStringSubmatch(f.String())
			return match != nil && len(match[1]) >= min && len(match[1]) <= max
		},
		replace: fixed(map[string]string{"decimal": places}),
	}
}

// MultipleOf passes a number that is a multiple of n.
func MultipleOf[T Number](n T) validation.Rule {
	step := float64(n)

	return check{
		name: "multiple_of",
		passes: func(f validation.Field) bool {
			value, ok := f.Number()
			if !ok || step == 0 {
				return false
			}
			quotient := value / step
			return math.Abs(quotient-math.Round(quotient)) < 1e-9*math.Max(1, math.Abs(quotient))
		},
		replace: fixed(map[string]string{"value": format(step)}),
	}
}

// Contains passes a list that includes every one of the values.
func Contains[T Scalar](values ...T) validation.Rule {
	wanted := texts(values)

	return check{name: "contains", passes: func(f validation.Field) bool {
		items := itemTexts(f)
		return items != nil && !slices.ContainsFunc(wanted, func(value string) bool { return !slices.Contains(items, value) })
	}, replace: fixed(map[string]string{"values": joined(wanted)})}
}

// DoesntContain passes a list that includes none of the values.
func DoesntContain[T Scalar](values ...T) validation.Rule {
	forbidden := texts(values)

	return check{name: "doesnt_contain", passes: func(f validation.Field) bool {
		items := itemTexts(f)
		return items != nil && !slices.ContainsFunc(forbidden, func(value string) bool { return slices.Contains(items, value) })
	}, replace: fixed(map[string]string{"values": joined(forbidden)})}
}

// AllowedKeys passes a map or object whose keys are all among keys, such as
// a field of settings that accepts only the ones you expect:
//
//	"preferences": {rule.AllowedKeys("theme", "locale")},
//
// Its message may name the keys that aren't allowed with :unexpected.
func AllowedKeys(keys ...string) validation.Rule {
	return check{
		name: "allowed_keys",
		passes: func(f validation.Field) bool {
			submitted, ok := keysOf(f)
			return ok && !slices.ContainsFunc(submitted, func(key string) bool { return !slices.Contains(keys, key) })
		},
		replace: func(f validation.Field) map[string]string {
			submitted, _ := keysOf(f)
			unexpected := slices.DeleteFunc(submitted, func(key string) bool { return slices.Contains(keys, key) })
			return map[string]string{"values": joined(keys), "unexpected": joined(unexpected)}
		},
	}
}

// RequiredKeys passes a map or object that has every one of keys. It
// doesn't require the field itself, so add [Required] for that.
func RequiredKeys(keys ...string) validation.Rule {
	return check{
		name: "required_keys",
		passes: func(f validation.Field) bool {
			submitted, ok := keysOf(f)
			return ok && !slices.ContainsFunc(keys, func(key string) bool { return !slices.Contains(submitted, key) })
		},
		replace: fixed(map[string]string{"values": joined(keys)}),
	}
}

// keysOf returns the keys of a map or object field, or of a list's indexes.
func keysOf(f validation.Field) ([]string, bool) {
	switch f.Value.(type) {
	case []any, map[string]any:
	default:
		return nil, false
	}

	var keys []string
	for _, item := range f.Items() {
		keys = append(keys, strings.TrimPrefix(item.Path, f.Path+"."))
	}

	return keys, true
}

func sized(name string, replace map[string]string, passes func(size float64) bool) validation.Rule {
	return check{
		name: name,
		passes: func(f validation.Field) bool {
			size, ok := f.Size()
			return ok && passes(size)
		},
		replace: fixed(replace),
	}
}

func compared(name, other string, passes func(size, limit float64) bool) validation.Rule {
	return check{
		name: name,
		passes: func(f validation.Field) bool {
			o := f.Other(other)
			size, ok := f.Size()
			limit, otherOK := o.Size()
			return ok && otherOK && o.Kind() == f.Kind() && passes(size, limit)
		},
		replace: func(f validation.Field) map[string]string {
			o := f.Other(other)
			if limit, ok := o.Size(); ok {
				return map[string]string{"value": format(limit)}
			}
			return map[string]string{"value": o.Label()}
		},
	}
}

func itemTexts(f validation.Field) []string {
	switch f.Value.(type) {
	case []any, map[string]any:
	default:
		return nil
	}

	items := []string{}
	for _, item := range f.Items() {
		items = append(items, display(item))
	}

	return items
}

func joined(values []string) string {
	return strings.Join(values, ", ")
}
