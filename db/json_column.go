package db

import (
	"database/sql/driver"
	"encoding/json/v2"
	"fmt"
	"reflect"
)

// JSON is a column that holds a value as JSON, such as a list, a map, or a
// struct of settings. V is the value, as in [database/sql.Null]:
//
//	type Ticket struct {
//		ID       int64                   `json:"id"`
//		Steps    db.JSON[[]string]       `json:"steps"`
//		Settings *db.JSON[TicketSettings] `json:"settings"`
//	}
//
//	ticket := models.Ticket{Steps: db.JSON[[]string]{V: steps}}
//	first := ticket.Steps.V[0]
//
// A query binds a JSON as the JSON of V, and scans a column into one by
// decoding it, with encoding/json/v2. Declare the field as a pointer when
// the column is nullable, so that nil is NULL. A JSON encodes as V and
// decodes into V, so a model returned as JSON holds the value itself, as
// in "steps": ["Log in", "Open Billing"].
type JSON[T any] struct {
	V T
}

// Value returns V's JSON, as text, which every driver writes to a JSON
// column.
func (j JSON[T]) Value() (driver.Value, error) {
	data, err := json.Marshal(j.V)
	if err != nil {
		return nil, fmt.Errorf("db: the %s doesn't encode as JSON: %w", reflect.TypeFor[T](), err)
	}

	return string(data), nil
}

// Scan sets V to what src, a column's JSON, decodes to. Drivers return a
// JSON column as text or as bytes.
func (j *JSON[T]) Scan(src any) error {
	var data []byte
	switch src := src.(type) {
	case string:
		data = []byte(src)
	case []byte:
		data = src
	case nil:
		return fmt.Errorf("db: the column is NULL, which a db.JSON[%s] can't hold: declare the field as a *db.JSON", reflect.TypeFor[T]())
	default:
		return fmt.Errorf("db: a JSON column holds text, but this one holds a %T", src)
	}

	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("db: the column isn't the JSON of a %s: %w", reflect.TypeFor[T](), err)
	}
	j.V = value

	return nil
}

// MarshalJSON encodes V.
func (j JSON[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(j.V)
}

// UnmarshalJSON decodes data into V.
func (j *JSON[T]) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &j.V)
}
