// Package middleware holds the middleware that Laravel applications run by
// default: encrypted cookies, sessions, CSRF protection, trusted hosts,
// CORS, method spoofing, input cleanup, signed URLs, and cache headers.
//
// A middleware with settings is a struct, and its zero value is the default
// behavior:
//
//	route.Middleware(middleware.CacheHeaders{Public: true, MaxAge: time.Hour}).
//		Get("/pricing", pricing.Show)
//
// The struct's type is the middleware's identity, so the same literal
// without settings removes or replaces it in a stack.
package middleware
