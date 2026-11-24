package model

import (
	"maps"
	"reflect"
	"slices"

	"github.com/laravel/go-framework/db"
)

// Created is the event that [Create], and the writes that insert as it
// does, such as [FirstOrCreate] and [CreateRelated], dispatch once they
// insert a model, with the write's context. Model is the row as the
// database stored it.
type Created[T any] struct {
	Model T
}

// Updated is the event that [Update], [Save], and [UpdateOrCreate]
// dispatch once they update a model's row. Model is the model as the
// database stored it, and Changes are the columns whose values the write
// changed.
type Updated[T any] struct {
	Model   T
	Changes []Change
}

// Changed returns the change to column, and whether the write changed it:
//
//	if change, ok := e.Changed("email"); ok {
//		previous := change.Old.(string)
//		// Tell the previous address about the change...
//	}
func (e Updated[T]) Changed(column string) (Change, bool) {
	for _, change := range e.Changes {
		if change.Column == column {
			return change, true
		}
	}

	return Change{}, false
}

// A Change is a column that a write changed, with its value before the
// write and its value after.
type Change struct {
	Column string
	Old    any
	New    any
}

// Deleted is the event that [Delete] dispatches once it deletes a model's
// row. Model is the model whose row is gone.
type Deleted[T any] struct {
	Model T
}

// changes returns the columns among values whose fields differ between
// before and after, in the order of the model's fields.
func (s *schema) changes(before, after reflect.Value, values db.Values) []Change {
	var changes []Change
	for _, f := range s.fields {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(values)), func(c string) bool { return jsonColumn(c) == f.Column }) {
			continue
		}
		old, value := f.Value(before).Interface(), f.Value(after).Interface()
		if !reflect.DeepEqual(old, value) {
			changes = append(changes, Change{Column: f.Column, Old: old, New: value})
		}
	}

	return changes
}
