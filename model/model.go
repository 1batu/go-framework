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
	name     string
	table    string
	fields   []field
	byColumn map[string]field
	key      field
	// createdAt and updatedAt are the timestamp fields, or nil.
	createdAt, updatedAt *field
}

type field struct {
	column string
	index  []int
	typ    reflect.Type
	// fallback marks a db:",default" field, which an insert leaves out when
	// it's zero so the column's default applies.
	fallback bool
}

var timeType = reflect.TypeFor[time.Time]()

// schemaOf reads T's fields. It panics when T isn't a struct with an ID
// field, since that's a mistake in the program.
func schemaOf[T any]() *schema {
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Struct {
		panic(fmt.Sprintf("model: a model is a struct with an ID field, but %s is a %s", t, t.Kind()))
	}

	s := &schema{name: t.Name(), table: tableName(t), byColumn: map[string]field{}}
	if named, ok := any(new(T)).(interface{ TableName() string }); ok {
		s.table = named.TableName()
	}

	id, hasID := t.FieldByName("ID")
	for _, f := range db.Fields(t) {
		structField := t.FieldByIndex(f.Index)
		_, options, _ := strings.Cut(structField.Tag.Get("db"), ",")
		field := field{column: f.Column, index: f.Index, typ: structField.Type, fallback: slices.Contains(strings.Split(options, ","), "default")}
		s.fields = append(s.fields, field)
		s.byColumn[f.Column] = field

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
	if s.key.index == nil {
		panic(fmt.Sprintf("model: a model's key is its ID field, but %s has no ID column", t))
	}

	return s
}

// tableName is a type's name in snake case, with its last word made plural.
func tableName(t reflect.Type) string {
	name := db.ColumnName(t.Name())
	i := strings.LastIndex(name, "_") + 1

	return name[:i] + plural(name[i:])
}

var irregular = map[string]string{
	"person": "people", "child": "children", "man": "men", "woman": "women",
	"mouse": "mice", "foot": "feet", "tooth": "teeth", "goose": "geese",
}

var uncountable = []string{"data", "equipment", "information", "media", "metadata", "news", "series", "sheep", "species", "staff"}

// plural returns an English word's plural, for the common cases. A model
// whose table doesn't follow them has a TableName method.
func plural(word string) string {
	if p, ok := irregular[word]; ok {
		return p
	}
	if slices.Contains(uncountable, word) {
		return word
	}
	for suffix, p := range irregular {
		if strings.HasSuffix(word, suffix) && len(suffix) > 3 {
			return strings.TrimSuffix(word, suffix) + p
		}
	}

	switch {
	case strings.HasSuffix(word, "sis"):
		return strings.TrimSuffix(word, "is") + "es"
	case strings.HasSuffix(word, "y") && len(word) > 1 && !strings.ContainsRune("aeiou", rune(word[len(word)-2])):
		return strings.TrimSuffix(word, "y") + "ies"
	case strings.HasSuffix(word, "s"), strings.HasSuffix(word, "x"), strings.HasSuffix(word, "z"),
		strings.HasSuffix(word, "ch"), strings.HasSuffix(word, "sh"):
		return word + "es"
	}

	return word + "s"
}

// check panics when column isn't one of the model's, naming the columns it
// has. Column names are part of the program, so a typo is a bug that the
// first test to run the query finds.
func (s *schema) check(column string) {
	if _, ok := s.byColumn[column]; ok {
		return
	}

	columns := make([]string, len(s.fields))
	for i, f := range s.fields {
		columns[i] = f.column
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
	return v.FieldByIndex(s.key.index).Interface()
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
	target := v.FieldByIndex(f.index)
	if onlyZero && !target.IsZero() {
		return
	}
	if f.typ == timeType {
		target.Set(reflect.ValueOf(at))
	} else {
		target.Set(reflect.ValueOf(&at))
	}
}
