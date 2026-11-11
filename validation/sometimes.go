package validation

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// Sometimes holds a field that a request may leave out, such as one of a
// JSON PATCH request that sends only the fields the user changed. Present
// reports whether the request sent the field, even as null, and Value holds
// what it sent:
//
//	type EditProfile struct {
//		Name validation.Sometimes[string]  `json:"name"`
//		Bio  validation.Sometimes[*string] `json:"bio"`
//	}
//
// Bind and Validate fill it. When the request leaves the field out,
// validation skips all of the field's rules, rule.Required included, and the
// rules of the fields inside it.
//
// As JSON, it is its Value. A field tagged omitzero is left out when Present
// is false.
type Sometimes[T any] struct {
	Value   T
	Present bool
}

// Get returns the value and whether the request sent it.
func (s Sometimes[T]) Get() (T, bool) {
	return s.Value, s.Present
}

// IsZero reports whether the request left the field out.
func (s Sometimes[T]) IsZero() bool {
	return !s.Present
}

// MarshalJSONTo writes the value.
func (s Sometimes[T]) MarshalJSONTo(enc *jsontext.Encoder) error {
	return json.MarshalEncode(enc, s.Value)
}

// UnmarshalJSONFrom reads the value, and marks it present.
func (s *Sometimes[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	s.Present = true

	return json.UnmarshalDecode(dec, &s.Value)
}
