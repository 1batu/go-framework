// Package web holds the types every part of the HTTP layer shares: the
// request, the response, handlers, middleware, and errors.
//
// A handler takes a request and returns a response or an error:
//
//	func Show(r *web.Request) (*web.Response, error) {
//		user, err := find(r.Context(), r.PathValue("user"))
//		if err != nil {
//			return nil, err
//		}
//
//		return web.JSON(user), nil
//	}
//
// A [Request] embeds the standard *http.Request, so its context, headers, and
// URL are the ones every Go library expects. A [Response] is a value until the
// kernel writes it, so middleware can change its status, headers, and cookies
// after the handler returns.
package web

import (
	"reflect"
	"slices"
)

// A Handler responds to a request. A returned error becomes an error
// response: see [Error] for how the status is chosen.
type Handler func(r *Request) (*Response, error)

// Next calls the rest of the middleware and the handler. It returns a
// response even when the handler fails, because the error has been turned
// into its response by then.
type Next func(r *Request) *Response

// Middleware runs around a handler. It can respond without calling next,
// change the request it passes on, and change the response that comes back.
type Middleware interface {
	Handle(r *Request, next Next) (*Response, error)
}

// MiddlewareFunc makes a function a [Middleware].
type MiddlewareFunc func(r *Request, next Next) (*Response, error)

func (f MiddlewareFunc) Handle(r *Request, next Next) (*Response, error) {
	return f(r, next)
}

// Through returns h wrapped in the given middleware. The first runs
// outermost.
func (h Handler) Through(middleware ...Middleware) Handler {
	for _, m := range slices.Backward(middleware) {
		inner := h
		h = func(r *Request) (*Response, error) {
			return m.Handle(r, inner.Respond)
		}
	}

	return h
}

// Respond runs h and returns its response. An error or a panic becomes the
// error's response, and is reported when it is a server error.
func (h Handler) Respond(r *Request) (res *Response) {
	defer func() {
		if value := recover(); value != nil {
			res = r.state.kernel.renderError(r, recovered(value))
		}
	}()

	res, err := h(r)
	if err == nil && res == nil {
		res = NoContent()
	}
	if err == nil {
		err = res.finish(r)
	}
	if err != nil {
		return r.state.kernel.renderError(r, err)
	}

	return res
}

// A Stack is an ordered list of middleware.
type Stack []Middleware

// Append adds middleware to the end of the stack, closest to the handler.
func (s *Stack) Append(middleware ...Middleware) {
	*s = append(*s, middleware...)
}

// Prepend adds middleware to the start of the stack, furthest from the
// handler.
func (s *Stack) Prepend(middleware ...Middleware) {
	*s = append(slices.Clone(middleware), *s...)
}

// Remove takes every middleware of the same type as one of the given out of
// the stack. The values' fields don't matter, so middleware.TrimStrings{}
// removes a TrimStrings with any settings.
func (s *Stack) Remove(middleware ...Middleware) {
	*s = slices.DeleteFunc(*s, func(m Middleware) bool {
		return slices.ContainsFunc(middleware, func(other Middleware) bool { return sameType(m, other) })
	})
}

// Replace swaps the middleware of the same type as m for m, keeping its
// place. It reports whether the stack had one.
func (s *Stack) Replace(m Middleware) bool {
	replaced := false
	for i, current := range *s {
		if sameType(current, m) {
			(*s)[i] = m
			replaced = true
		}
	}

	return replaced
}

// sameType reports whether two middleware are the same kind. Functions have
// one type between them, so they are the same when they are the same
// function.
func sameType(a, b Middleware) bool {
	af, aIsFunc := a.(MiddlewareFunc)
	bf, bIsFunc := b.(MiddlewareFunc)
	if aIsFunc || bIsFunc {
		return aIsFunc && bIsFunc && reflect.ValueOf(af).Pointer() == reflect.ValueOf(bf).Pointer()
	}

	return indirect(reflect.TypeOf(a)) == indirect(reflect.TypeOf(b))
}

func indirect(t reflect.Type) reflect.Type {
	if t != nil && t.Kind() == reflect.Pointer {
		return t.Elem()
	}

	return t
}
