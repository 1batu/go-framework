package db

import (
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode"
)

// A Field is a struct field that maps to a column.
type Field struct {
	// Column is the column's name.
	Column string
	// Index is the field's index, for [reflect.Value.FieldByIndex].
	Index []int
}

// Fields returns the columns of a struct type. A field's column is its name
// in snake case, so PublishedAt is published_at, unless a db tag names
// another column, as in db:"email_address". A db:"-" field isn't a column,
// and an embedded struct adds its fields.
func Fields(t reflect.Type) []Field {
	var out []Field
	for i := range t.NumField() {
		f := t.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("db"), ",")
		switch {
		case tag == "-" || !f.IsExported():
			continue
		case f.Anonymous && tag == "" && f.Type.Kind() == reflect.Struct && f.Type != timeType:
			for _, inner := range Fields(f.Type) {
				out = append(out, Field{Column: inner.Column, Index: append([]int{i}, inner.Index...)})
			}
			continue
		}

		column := tag
		if column == "" {
			column = ColumnName(f.Name)
		}
		out = append(out, Field{Column: column, Index: []int{i}})
	}

	return out
}

var timeType = reflect.TypeFor[time.Time]()

// ColumnName returns the column for a Go field name: the name in snake
// case, so UserID is user_id and PublishedAt is published_at.
func ColumnName(name string) string {
	runes := []rune(name)
	var out strings.Builder
	for i, r := range runes {
		if unicode.IsUpper(r) {
			startsWord := i > 0 && (unicode.IsLower(runes[i-1]) || i+1 < len(runes) && unicode.IsLower(runes[i+1]))
			if startsWord {
				out.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		out.WriteRune(r)
	}

	return out.String()
}

// scanAll scans every row into dst, a pointer to a slice.
func scanAll(rows *sql.Rows, dst any) error {
	defer rows.Close()

	slice := reflect.ValueOf(dst)
	if slice.Kind() != reflect.Pointer || slice.Elem().Kind() != reflect.Slice {
		panic(fmt.Sprintf("db: scanning rows needs a pointer to a slice, but it was given %T", dst))
	}
	slice = slice.Elem()
	slice.SetLen(0)

	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	for rows.Next() {
		item := reflect.New(slice.Type().Elem())
		if err := scanRow(rows, columns, item); err != nil {
			return err
		}
		slice.Set(reflect.Append(slice, item.Elem()))
	}

	return rows.Err()
}

// scanOne scans the first row into dst, a pointer.
func scanOne(rows *sql.Rows, dst any, table string) error {
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return &NotFoundError{Table: table}
	}

	return scanRow(rows, columns, reflect.ValueOf(dst))
}

// scanRow scans the current row into ptr, which points to a struct or to a
// single value. A struct ignores columns it has no field for.
func scanRow(rows *sql.Rows, columns []string, ptr reflect.Value) error {
	target := ptr.Elem()
	if _, scanner := ptr.Interface().(sql.Scanner); scanner || target.Kind() != reflect.Struct || target.Type() == timeType {
		return rows.Scan(ptr.Interface())
	}

	byColumn := map[string][]int{}
	for _, f := range Fields(target.Type()) {
		byColumn[f.Column] = f.Index
	}

	dests := make([]any, len(columns))
	for i, column := range columns {
		index, ok := byColumn[column]
		if !ok {
			dests[i] = new(any)
			continue
		}
		dests[i] = target.FieldByIndex(index).Addr().Interface()
	}

	return rows.Scan(dests...)
}
