package laravel

import (
	"fmt"
	"reflect"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"
)

// routeKey returns what a URL holds for a route parameter's value: a
// model's column, or its route key, which is its ID unless it has a
// RouteKeyName method, as for model.FromRoute. A value that isn't a model
// is returned as it is.
func routeKey(value any, column string) (any, error) {
	m := reflect.Indirect(reflect.ValueOf(value))
	if m.Kind() != reflect.Struct {
		return value, nil
	}
	id, err := model.KeyField(m.Type())
	if err != nil {
		return value, nil
	}
	if named, ok := reflect.New(m.Type()).Interface().(interface{ RouteKeyName() string }); ok && column == "" {
		column = named.RouteKeyName()
	}
	if column == "" {
		return m.FieldByIndex(id.Index).Interface(), nil
	}

	for _, f := range db.Fields(m.Type()) {
		if f.Column == column {
			return m.FieldByIndex(f.Index).Interface(), nil
		}
	}

	return nil, fmt.Errorf("%s has no %s column", m.Type(), column)
}
