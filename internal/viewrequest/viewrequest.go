// Package viewrequest carries the request a view renders for, from package
// web, which renders views, to package view, whose helpers read it.
package viewrequest

import "context"

type key struct{}

// With returns ctx carrying the request, a *web.Request.
func With(ctx context.Context, request any) context.Context {
	return context.WithValue(ctx, key{}, request)
}

// From returns the request ctx carries, or nil.
func From(ctx context.Context) any {
	return ctx.Value(key{})
}
