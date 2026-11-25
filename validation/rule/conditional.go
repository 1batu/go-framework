package rule

import (
	"slices"
	"strings"

	"github.com/laravel/go-framework/validation"
)

// RequiredIf makes a field required when another field holds one of the
// values, such as RequiredIf("delivery", "ship").
func RequiredIf(other string, values ...string) validation.Rule {
	return when("required_if", other, func(o validation.Field) bool { return is(o, values) }, filled, otherAndValue(other))
}

// RequiredUnless makes a field required unless another field holds one of
// the values.
func RequiredUnless(other string, values ...string) validation.Rule {
	return when("required_unless", other, func(o validation.Field) bool { return !is(o, values) }, filled, otherAndValues(other, values))
}

// RequiredIfAccepted makes a field required when another field is
// [Accepted].
func RequiredIfAccepted(other string) validation.Rule {
	return when("required_if_accepted", other, accepted, filled, otherLabel(other))
}

// RequiredIfDeclined makes a field required when another field is
// [Declined].
func RequiredIfDeclined(other string) validation.Rule {
	return when("required_if_declined", other, declined, filled, otherLabel(other))
}

// RequiredWith makes a field required when any of the other fields isn't
// empty.
func RequiredWith(others ...string) validation.Rule {
	return withOthers("required_with", others, filled, func(f validation.Field) bool { return countFilled(f, others) > 0 })
}

// RequiredWithAll makes a field required when none of the other fields is
// empty.
func RequiredWithAll(others ...string) validation.Rule {
	return withOthers("required_with_all", others, filled, func(f validation.Field) bool { return countFilled(f, others) == len(others) })
}

// RequiredWithout makes a field required when any of the other fields is
// empty.
func RequiredWithout(others ...string) validation.Rule {
	return withOthers("required_without", others, filled, func(f validation.Field) bool { return countFilled(f, others) < len(others) })
}

// RequiredWithoutAll makes a field required when all the other fields are
// empty.
func RequiredWithoutAll(others ...string) validation.Rule {
	return withOthers("required_without_all", others, filled, func(f validation.Field) bool { return countFilled(f, others) == 0 })
}

// ProhibitedIf makes a field [Prohibited] when another field holds one of
// the values.
func ProhibitedIf(other string, values ...string) validation.Rule {
	return prohibited(when("prohibited_if", other, func(o validation.Field) bool { return is(o, values) }, empty, otherAndValue(other)))
}

// ProhibitedUnless makes a field [Prohibited] unless another field holds one
// of the values.
func ProhibitedUnless(other string, values ...string) validation.Rule {
	return prohibited(when("prohibited_unless", other, func(o validation.Field) bool { return !is(o, values) }, empty, otherAndValues(other, values)))
}

// ProhibitedIfAccepted makes a field [Prohibited] when another field is
// [Accepted].
func ProhibitedIfAccepted(other string) validation.Rule {
	return prohibited(when("prohibited_if_accepted", other, accepted, empty, otherLabel(other)))
}

// ProhibitedIfDeclined makes a field [Prohibited] when another field is
// [Declined].
func ProhibitedIfDeclined(other string) validation.Rule {
	return prohibited(when("prohibited_if_declined", other, declined, empty, otherLabel(other)))
}

// Prohibits requires the other fields to be empty when this one isn't.
func Prohibits(others ...string) validation.Rule {
	return check{
		name:   "prohibits",
		passes: func(f validation.Field) bool { return countFilled(f, others) == 0 },
		replace: func(f validation.Field) map[string]string {
			return map[string]string{"other": labels(f, others, " / ")}
		},
	}
}

// AcceptedIf makes a field [Accepted] when another field holds one of the
// values.
func AcceptedIf(other string, values ...string) validation.Rule {
	return when("accepted_if", other, func(o validation.Field) bool { return is(o, values) }, accepted, otherAndValue(other))
}

// DeclinedIf makes a field [Declined] when another field holds one of the
// values.
func DeclinedIf(other string, values ...string) validation.Rule {
	return when("declined_if", other, func(o validation.Field) bool { return is(o, values) }, declined, otherAndValue(other))
}

// PresentIf makes a field [Present] when another field holds one of the
// values. Unlike [RequiredIf], it passes a field that the request sends
// empty.
func PresentIf(other string, values ...string) validation.Rule {
	return when("present_if", other, func(o validation.Field) bool { return is(o, values) }, present, otherAndValue(other))
}

// PresentUnless makes a field [Present] unless another field holds one of
// the values.
func PresentUnless(other string, values ...string) validation.Rule {
	return when("present_unless", other, func(o validation.Field) bool { return !is(o, values) }, present, otherAndValueOf(other, values))
}

// PresentWith makes a field [Present] when the request sends any of the
// other fields.
func PresentWith(others ...string) validation.Rule {
	return withOthers("present_with", others, present, func(f validation.Field) bool { return countPresent(f, others) > 0 })
}

// PresentWithAll makes a field [Present] when the request sends every one of
// the other fields.
func PresentWithAll(others ...string) validation.Rule {
	return withOthers("present_with_all", others, present, func(f validation.Field) bool { return countPresent(f, others) == len(others) })
}

// MissingIf makes a field [Missing] when another field holds one of the
// values. Unlike [ProhibitedIf], it fails a field that the request sends
// empty.
func MissingIf(other string, values ...string) validation.Rule {
	return when("missing_if", other, func(o validation.Field) bool { return is(o, values) }, missing, otherAndValue(other))
}

// MissingUnless makes a field [Missing] unless another field holds one of
// the values.
func MissingUnless(other string, values ...string) validation.Rule {
	return when("missing_unless", other, func(o validation.Field) bool { return !is(o, values) }, missing, otherAndValueOf(other, values))
}

// MissingWith makes a field [Missing] when the request sends any of the
// other fields.
func MissingWith(others ...string) validation.Rule {
	return withOthers("missing_with", others, missing, func(f validation.Field) bool { return countPresent(f, others) > 0 })
}

// MissingWithAll makes a field [Missing] when the request sends every one of
// the other fields.
func MissingWithAll(others ...string) validation.Rule {
	return withOthers("missing_with_all", others, missing, func(f validation.Field) bool { return countPresent(f, others) == len(others) })
}

// when returns a rule that applies test to a field when condition holds for
// the other field.
func when(name, other string, condition, test func(validation.Field) bool, replace func(validation.Field) map[string]string) check {
	return check{
		name:     name,
		implicit: true,
		passes: func(f validation.Field) bool {
			return !condition(f.Other(other)) || test(f)
		},
		replace: replace,
	}
}

// withOthers returns a rule that applies test to a field when applies holds
// for the other fields.
func withOthers(name string, others []string, test, applies func(validation.Field) bool) validation.Rule {
	return check{
		name:     name,
		implicit: true,
		passes: func(f validation.Field) bool {
			return !applies(f) || test(f)
		},
		replace: func(f validation.Field) map[string]string {
			return map[string]string{"values": labels(f, others, " / ")}
		},
	}
}

// prohibited returns c as a rule that isn't implicit. An empty field passes
// it anyway, and its failure doesn't stop the field's later rules, as in
// Laravel, so a user who sent a field they shouldn't have also learns
// what's wrong with its value.
func prohibited(c check) check {
	c.implicit = false

	return c
}

func empty(f validation.Field) bool {
	return f.Empty()
}

func is(f validation.Field, values []string) bool {
	return slices.Contains(values, display(f))
}

func countFilled(f validation.Field, others []string) int {
	count := 0
	for _, other := range others {
		if filled(f.Other(other)) {
			count++
		}
	}

	return count
}

func countPresent(f validation.Field, others []string) int {
	count := 0
	for _, other := range others {
		if f.Other(other).Present {
			count++
		}
	}

	return count
}

func otherLabel(other string) func(validation.Field) map[string]string {
	return func(f validation.Field) map[string]string {
		return map[string]string{"other": f.Other(other).Label()}
	}
}

func otherAndValue(other string) func(validation.Field) map[string]string {
	return func(f validation.Field) map[string]string {
		o := f.Other(other)

		return map[string]string{"other": o.Label(), "value": display(o)}
	}
}

func otherAndValues(other string, values []string) func(validation.Field) map[string]string {
	return func(f validation.Field) map[string]string {
		return map[string]string{"other": f.Other(other).Label(), "values": strings.Join(values, ", ")}
	}
}

// otherAndValueOf names the values in :value, for a rule whose message reads
// "unless :other is :value".
func otherAndValueOf(other string, values []string) func(validation.Field) map[string]string {
	return func(f validation.Field) map[string]string {
		return map[string]string{"other": f.Other(other).Label(), "value": strings.Join(values, ", ")}
	}
}
