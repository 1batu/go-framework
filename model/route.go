package model

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	"github.com/laravel/go-framework/db"
)

// Request is what FromRoute reads from a request: its context, which
// carries the application, and its route parameters. A *web.Request is one.
type Request interface {
	context.Context
	PathValue(name string) string
}

// FromRoute returns the model of type T that the route parameter named
// param refers to, by the model's route key:
//
//	post, err := model.FromRoute[models.Post](r, "post")
//	if err != nil {
//		return web.Fail(err) // a 404 when no post has the key
//	}
//
// The route key is the ID, unless the model has a RouteKeyName method that
// names another column, such as slug. The parameter is parsed to the type
// of the key's field, and one that doesn't parse, such as hello for an
// int64 ID, finds nothing, so it responds with a 404 too.
func FromRoute[T any](r Request, param string) (T, error) {
	return Query[T]().FromRoute(r, param)
}

// FromRouteBy returns the model of type T whose column holds the route
// parameter named param, for a route that finds the model by another
// column than its route key, such as a public page that finds posts by
// slug:
//
//	post, err := model.FromRouteBy[models.Post](r, "post", "slug")
//
// It parses the parameter as [FromRoute] does, to the type of the column's
// field.
func FromRouteBy[T any](r Request, param, column string) (T, error) {
	return Query[T]().FromRouteBy(r, param, column)
}

// FromRoute returns the matching model that the route parameter named
// param refers to, by the field the route named (such as {post:slug}) or the
// model's route key, as [FromRoute] does. The builder's clauses apply, so a
// route may find only published posts, and a nested route may find only the
// parent's own child through a relationship, which responds with a 404 for
// another user's post:
//
//	post, err := model.Related[models.Post](&user, "posts").FromRoute(r, "post")
func (b *Builder[T]) FromRoute(r Request, param string) (T, error) {
	if fielded, ok := r.(interface{ RouteField(string) string }); ok {
		if column := fielded.RouteField(param); column != "" {
			return b.FromRouteBy(r, param, column)
		}
	}

	return b.findBy(r, b.schema.routeKey(), r.PathValue(param))
}

// FromRouteBy returns the matching model whose column holds the route
// parameter named param, as [FromRouteBy] does, with the builder's
// clauses.
func (b *Builder[T]) FromRouteBy(r Request, param, column string) (T, error) {
	return b.findBy(r, b.schema.fields[b.schema.fieldIndex(column)], r.PathValue(param))
}

// findBy returns the model whose field holds text, parsed to the field's
// type.
func (b *Builder[T]) findBy(ctx context.Context, f field, text string) (T, error) {
	key, ok := parse(f.typ, text)
	if !ok {
		var zero T
		return zero, &db.NotFoundError{Table: b.schema.table}
	}

	return b.Where(f.Column, "=", key).First(ctx)
}

// RouteKey returns the value of the model's route key, which a URL to the
// model's page holds, such as its slug when the model has a RouteKeyName
// method that names the slug column:
//
//	return web.RedirectRoute("posts.show", "post", model.RouteKey(&post))
func RouteKey[T any](m *T) any {
	return schemaOf[T]().routeKey().Value(reflect.ValueOf(m).Elem()).Interface()
}

// routeKey returns the field that a route parameter finds the model by.
func (s *schema) routeKey() field {
	if s.routeColumn == "" {
		return s.key
	}

	return s.fields[s.fieldIndex(s.routeColumn)]
}

// routeColumn reads the column that t's RouteKeyName method names, or "".
func routeColumn(t reflect.Type, s *schema) string {
	named, ok := reflect.New(t).Interface().(interface{ RouteKeyName() string })
	if !ok {
		return ""
	}
	column := named.RouteKeyName()
	if !slices.ContainsFunc(s.fields, func(f field) bool { return f.Column == column }) {
		panic(fmt.Sprintf("model: %s's RouteKeyName names %q, which isn't one of its columns", s.name, column))
	}

	return column
}
