package model

import (
	"fmt"
	"reflect"
	"strings"
)

// Associate sets m's belongs_to relationship to parent, a model or a
// pointer to one: m's foreign key takes the parent's key, and the
// relationship's field holds a copy of the parent, so it reads without a
// query:
//
//	model.Associate(&post, "user", &user)
//	err := model.Create(ctx, &post)
//
// Through a morph_to relationship, parent is any model that implements the
// relationship's interface, and Associate sets the type column to its
// morph name and the key column to its key:
//
//	model.Associate(&comment, "commentable", &video)
//
// It doesn't save m. It panics when the relationship isn't belongs_to or
// morph_to, or when parent isn't one of the relationship's models.
func Associate[T any](m *T, relation string, parent any) {
	s, r := parentOf[T](relation, "Associate")
	if r.kind == morphTo {
		s.associateMorph(reflect.ValueOf(m).Elem(), r, parent)
		return
	}
	related := schemaFor(r.related)
	p := reflect.ValueOf(parent)
	if p.Kind() == reflect.Pointer {
		p = p.Elem()
	}
	if p.Type() != related.model {
		panic(fmt.Sprintf("model: %s's %s is a %s, but Associate was given a %s", s.name, relation, related.model, reflect.TypeOf(parent)))
	}

	v := reflect.ValueOf(m).Elem()
	k := r.keys(s, related)
	owner := related.keyField(strings.TrimPrefix(k.remote, related.table+"."), r).Value(p)
	for owner.Kind() == reflect.Pointer && !owner.IsNil() {
		owner = owner.Elem()
	}
	foreign := s.keyField(k.local, r).Value(v)
	foreign.SetZero()
	if owner.Kind() != reflect.Pointer {
		if err := assign(foreign, owner.Interface()); err != nil {
			panic(fmt.Sprintf("model: Associate sets %s.%s to the %s's key: %v", s.name, k.local, related.name, err))
		}
	}
	copied := reflect.New(related.model)
	copied.Elem().Set(p)
	v.FieldByIndex(r.index).Set(copied)
}

// Associated reports whether m's belongs_to or morph_to relationship has a
// parent: whether its foreign key, or a morph_to relationship's key
// column, holds a value other than zero or NULL. It panics when the
// relationship is of another kind.
func Associated[T any](m *T, relation string) bool {
	s, r := parentOf[T](relation, "Associated")
	var column field
	if r.kind == morphTo {
		_, column = s.morphColumns(r)
	} else {
		column = s.keyField(r.keys(s, schemaFor(r.related)).local, r)
	}
	key, ok := keyValue(column.Value(reflect.ValueOf(m).Elem()))

	return ok && !reflect.ValueOf(key).IsZero()
}

// Relate sets related's foreign key to m's key, through m's has_one,
// has_many, morph_one, or morph_many relationship, without saving related,
// as [CreateRelated] does before it inserts. Through a morph_one or
// morph_many relationship, it sets related's type column to m's morph name
// too:
//
//	err := model.Relate(&post, "comments", &comment)
//
// A relationship through a join table links the models with a join row,
// not a column of related, so Relate changes nothing. It returns an error
// when m's key is null. It panics when the relationship is belongs_to or
// morph_to, or doesn't read R models.
func Relate[T, R any](m *T, relation string, related *R) error {
	s := writeSchema[T]("Relate")
	r := s.relation(relation)
	if r.kind == belongsTo || r.kind == morphTo {
		panic(fmt.Sprintf("model: Relate sets a foreign key that refers to the %s, but %s's %s is the %s's own foreign key: use Associate", s.name, s.name, relation, s.name))
	}
	r.readOnly(s, "Relate")
	target := schemaFor(r.related)
	if reflect.TypeFor[R]() != target.model {
		panic(fmt.Sprintf("model: %s's %s are %s models, but Relate was given a %s", s.name, relation, target.model, reflect.TypeFor[R]()))
	}
	if r.kind.joined() {
		return nil
	}
	relate, err := relater[R](s, r, target, reflect.ValueOf(m).Elem(), "Relate")
	if err != nil {
		return err
	}

	return relate(related)
}

// parentOf returns T's schema and its belongs_to or morph_to relationship
// called name, which refers to a parent through T's own columns. It panics
// when the relationship is of another kind.
func parentOf[T any](name, operation string) (*schema, *relation) {
	s := writeSchema[T](operation)
	r := s.relation(name)
	if r.kind != belongsTo && r.kind != morphTo {
		panic(fmt.Sprintf("model: %s reads a foreign key of the %s, but %s's %s is a %s relationship, not belongs_to or morph_to", operation, s.name, s.name, name, r.kind))
	}

	return s, r
}
