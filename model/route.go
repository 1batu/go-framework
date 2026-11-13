package model

import "context"

// Request is what FromRoute reads from a request: its context, which
// carries the application, and its route parameters. A *web.Request is one.
type Request interface {
	context.Context
	PathValue(name string) string
}

// FromRoute returns the model of type T whose ID is the route parameter
// named param, as [Find] does with the request:
//
//	post, err := model.FromRoute[models.Post](r, "post")
//	if err != nil {
//		return web.Fail(err) // a 404 when no post has the ID
//	}
func FromRoute[T any](r Request, param string) (T, error) {
	return Find[T](r, r.PathValue(param))
}
