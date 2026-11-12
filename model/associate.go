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
//	err := model.Create(ctx, conn, &post)
//
// It doesn't save m. It panics when the relationship isn't belongs_to, or
// when parent isn't the relationship's model.
func Associate[T any](m *T, relation string, parent any) {
	s, r, related := belongsToOf[T](relation, "Associate")
	p := reflect.ValueOf(parent)
	if p.Kind() == reflect.Pointer {
		p = p.Elem()
	}
	if p.Type() != related.model {
		panic(fmt.Sprintf("model: %s's %s is a %s, but Associate was given a %s", s.name, relation, related.model, reflect.TypeOf(parent)))
	}

	v := reflect.ValueOf(m).Elem()
	k := r.keys(s, related)
	owner, _ := keyValue(related.keyField(strings.TrimPrefix(k.remote, related.table+"."), r).Value(p))
	foreign := s.keyField(k.local, r).Value(v)
	foreign.SetZero()
	if err := assign(foreign, owner); err != nil {
		panic(fmt.Sprintf("model: Associate sets %s.%s to the %s's key: %v", s.name, k.local, related.name, err))
	}
	copied := reflect.New(related.model)
	copied.Elem().Set(p)
	v.FieldByIndex(r.index).Set(copied)
}

// Associated reports whether m's belongs_to relationship has a parent:
// whether its foreign key holds a value other than zero or NULL. It panics
// when the relationship isn't belongs_to.
func Associated[T any](m *T, relation string) bool {
	s, r, related := belongsToOf[T](relation, "Associated")
	key, ok := keyValue(s.keyField(r.keys(s, related).local, r).Value(reflect.ValueOf(m).Elem()))

	return ok && !reflect.ValueOf(key).IsZero()
}

// Relate sets related's foreign key to m's key, through m's has_one or
// has_many relationship, without saving related, as [CreateRelated] does
// before it inserts:
//
//	err := model.Relate(&post, "comments", &comment)
//
// A belongs_to_many relationship links the models with a join row, not a
// column of related, so Relate changes nothing. It returns an error when
// m's key is null. It panics when the relationship is belongs_to, or
// doesn't read R models.
func Relate[T, R any](m *T, relation string, related *R) error {
	s := writeSchema[T]("Relate")
	r := s.relation(relation)
	if r.kind == belongsTo {
		panic(fmt.Sprintf("model: Relate sets a foreign key that refers to the %s, but %s's %s is the %s's own foreign key: use Associate", s.name, s.name, relation, s.name))
	}
	target := schemaFor(r.related)
	if reflect.TypeFor[R]() != target.model {
		panic(fmt.Sprintf("model: %s's %s are %s models, but Relate was given a %s", s.name, relation, target.model, reflect.TypeFor[R]()))
	}
	if r.kind == belongsToMany {
		return nil
	}
	relate, err := relater[R](s, r, target, reflect.ValueOf(m).Elem(), "Relate")
	if err != nil {
		return err
	}

	return relate(related)
}

// belongsToOf returns T's schema, its belongs_to relationship called name,
// and the related model's schema. It panics when the relationship isn't
// belongs_to.
func belongsToOf[T any](name, operation string) (*schema, *relation, *schema) {
	s := writeSchema[T](operation)
	r := s.relation(name)
	if r.kind != belongsTo {
		panic(fmt.Sprintf("model: %s reads a foreign key of the %s, but %s's %s is a %s relationship, not belongs_to", operation, s.name, s.name, name, r.kind))
	}

	return s, r, schemaFor(r.related)
}
