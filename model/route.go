package model

import (
	"context"

	"github.com/laravel/go-framework/db"
)

// Request is what FromRoute reads from a request: its context, its
// database connection, and its route parameters. A *web.Request has all
// three.
type Request interface {
	Context() context.Context
	DB() *db.DB
	PathValue(name string) string
}

// FromRoute returns the model of type T whose ID is the route parameter
// named param, as [Find] does with the request's context and connection:
//
//	post, err := model.FromRoute[models.Post](r, "post")
//	if err != nil {
//		return web.Fail(err) // a 404 when no post has the ID
//	}
func FromRoute[T any](r Request, param string) (T, error) {
	return Find[T](r.Context(), r.DB(), r.PathValue(param))
}
