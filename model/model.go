// Package model reads and writes rows as Go structs. A model is a plain
// struct with an ID field, and its table is its type's name in snake case,
// made plural, so BlogPost is blog_posts. A TableName method names another
// table. Its columns are its fields, as the db package maps them.
//
//	type Post struct {
//		ID          int64      `json:"id"`
//		Title       string     `json:"title"`
//		Votes       int64      `json:"votes" db:",default"`
//		PublishedAt *time.Time `json:"published_at"`
//		CreatedAt   time.Time  `json:"created_at"`
//		UpdatedAt   time.Time  `json:"updated_at"`
//	}
//
//	posts, err := model.Query[Post](conn).Where("votes", ">", 100).Latest("published_at").Get(ctx)
//	post, err := model.Find[Post](ctx, conn, r.PathValue("post"))
//	err = model.Create(ctx, conn, &post)
//	err = model.Update(ctx, conn, &post, db.Values{"title": form.Title})
//
// A missing row is a [*db.NotFoundError], which responds with a 404.
//
// A field tagged model:"belongs_to", "has_one", "has_many", or
// "belongs_to_many" is a relationship, not a column. A query loads it with
// [Builder.With]:
//
//	type Post struct {
//		// ...
//		User     *User     `json:"user,omitzero" model:"belongs_to"`
//		Comments []Comment `json:"comments,omitzero" model:"has_many"`
//	}
//
//	posts, err := model.Query[Post](conn).With("user", "comments.user").Get(ctx)
package model

import (
	"encoding"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/laravel/go-framework/db"
)

// schema is what the package knows about a model type.
type schema struct {
	name   string
	table  string
	fields []field
	key    field
	// createdAt and updatedAt are the timestamp fields, or nil.
	createdAt, updatedAt *field
	relations            []*relation
}

type field struct {
	db.Field
	typ reflect.Type
	// fallback marks a db:",default" field, which an insert leaves out when
	// it's zero so the column's default applies.
	fallback bool
}

var timeType = reflect.TypeFor[time.Time]()

// schemaOf reads T's fields. It panics when T isn't a struct with an ID
// field, since that's a mistake in the program.
func schemaOf[T any]() *schema {
	return schemaFor(reflect.TypeFor[T]())
}

// schemaFor reads the fields of the model type t, as schemaOf does.
func schemaFor(t reflect.Type) *schema {
	if t.Kind() != reflect.Struct {
		panic(fmt.Sprintf("model: a model is a struct with an ID field, but %s is a %s", t, t.Kind()))
	}

	s := &schema{name: t.Name(), table: db.TableName(t.Name())}
	if named, ok := reflect.New(t).Interface().(interface{ TableName() string }); ok {
		s.table = named.TableName()
	}

	id, hasID := t.FieldByName("ID")
	for _, f := range db.Fields(t) {
		structField := t.FieldByIndex(f.Index)
		_, options, _ := strings.Cut(structField.Tag.Get("db"), ",")
		field := field{Field: f, typ: structField.Type, fallback: slices.Contains(strings.Split(options, ","), "default")}
		s.fields = append(s.fields, field)

		switch {
		case hasID && slices.Equal(f.Index, id.Index):
			s.key = field
		case (f.Column == "created_at" || f.Column == "updated_at") && (field.typ == timeType || field.typ == reflect.PointerTo(timeType)):
			if f.Column == "created_at" {
				s.createdAt = &field
			} else {
				s.updatedAt = &field
			}
		}
	}
	if s.key.Index == nil {
		panic(fmt.Sprintf("model: a model's key is its ID field, but %s has no ID column", t))
	}
	s.relations = relationsOf(t)

	return s
}

// check panics when column isn't one of the model's, naming the columns it
// has. Column names are part of the program, so a typo is a bug that the
// first test to run the query finds.
func (s *schema) check(column string) {
	if slices.ContainsFunc(s.fields, func(f field) bool { return f.Column == column }) {
		return
	}

	columns := make([]string, len(s.fields))
	for i, f := range s.fields {
		columns[i] = f.Column
	}
	panic(fmt.Sprintf("model: %s has no column %q: its columns are %s", s.name, column, strings.Join(columns, ", ")))
}

// column checks a column a read names and qualifies it with the table, so
// it stays unambiguous after a join. A column of another table, such as
// users.name, is left as it is.
func (s *schema) column(column string) string {
	table, name, qualified := strings.Cut(column, ".")
	if !qualified {
		name = table
	} else if table != s.table {
		return column
	}
	s.check(name)

	return s.table + "." + name
}

// parseKey converts a key from a URL to the type of the ID field. It
// reports false when the key doesn't parse, so it can match no row.
func (s *schema) parseKey(key string) (any, bool) {
	ptr := reflect.New(s.key.typ)
	if text, ok := ptr.Interface().(encoding.TextUnmarshaler); ok {
		err := text.UnmarshalText([]byte(key))
		return ptr.Elem().Interface(), err == nil
	}

	v := ptr.Elem()
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(key, 10, v.Type().Bits())
		v.SetInt(n)
		return v.Interface(), err == nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(key, 10, v.Type().Bits())
		v.SetUint(n)
		return v.Interface(), err == nil
	case reflect.String:
		v.SetString(key)
		return v.Interface(), true
	}

	return key, true
}

// keyOf returns the model's ID.
func (s *schema) keyOf(v reflect.Value) any {
	return s.key.Value(v).Interface()
}

// now is the time a write stamps: UTC, to the second, as the columns that
// the schema builder's Timestamps creates store it.
func now() time.Time {
	return time.Now().UTC().Truncate(time.Second)
}

// stamp sets a timestamp field to at. With onlyZero, it keeps a time the
// field already has, so an import can keep the original times.
func stamp(v reflect.Value, f *field, at time.Time, onlyZero bool) {
	if f == nil {
		return
	}
	target := f.Value(v)
	if onlyZero && !target.IsZero() {
		return
	}
	if f.typ == timeType {
		target.Set(reflect.ValueOf(at))
	} else {
		target.Set(reflect.ValueOf(&at))
	}
}
