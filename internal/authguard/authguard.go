// Package authguard carries a request's authentication from package auth,
// which logs users in, to Request.User in package web, which returns the
// logged-in user. It also checks the routes that auth's emails link to.
package authguard

import "context"

// Guard is a request's authentication for users of one type, U.
type Guard interface {
	// User returns a copy of the logged-in user as a *U, or a nil *U for a
	// guest.
	User() any
}

// key is the context key of the guard that a middleware made.
type key struct{}

// actingKey is the context key of the guard that auth.WithUser made.
type actingKey struct{}

// With returns ctx carrying the guard that a middleware made.
func With(ctx context.Context, g Guard) context.Context {
	return context.WithValue(ctx, key{}, g)
}

// WithActing returns ctx carrying the guard that auth.WithUser made.
func WithActing(ctx context.Context, g Guard) context.Context {
	return context.WithValue(ctx, actingKey{}, g)
}

// Without returns ctx without either guard, for work that doesn't run as
// the logged-in user, such as a queued job.
func Without(ctx context.Context) context.Context {
	return WithActing(With(ctx, nil), nil)
}

// Middleware returns the guard that a middleware made, or nil.
func Middleware(ctx context.Context) Guard {
	g, _ := ctx.Value(key{}).(Guard)

	return g
}

// Acting returns the guard that auth.WithUser made, or nil.
func Acting(ctx context.Context) Guard {
	g, _ := ctx.Value(actingKey{}).(Guard)

	return g
}

// Find returns the request's guard: the one a middleware made, or else the
// one auth.WithUser made, or nil.
func Find(ctx context.Context) Guard {
	if g := Middleware(ctx); g != nil {
		return g
	}

	return Acting(ctx)
}
