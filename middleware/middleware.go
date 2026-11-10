// Package middleware holds the middleware that Laravel applications run by
// default: encrypted cookies, sessions, trusted hosts, CORS, input cleanup,
// limits, timeouts, and cache headers.
//
// A middleware with settings is a struct, and its zero value is the default
// behavior:
//
//	r.Middleware(middleware.Timeout{After: 10 * time.Second}).Group(func(r *routing.Router) {
//		r.Get("/reports", reports.Index)
//	})
//
// The struct's type is the middleware's identity, so the same literal
// without settings removes or replaces it in a stack.
package middleware
