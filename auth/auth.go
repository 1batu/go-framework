// Package auth logs users in and out, protects routes, and checks what users
// may do.
//
// The [Session] middleware, in the web middleware group after StartSession,
// keeps the logged-in user's ID in the session:
//
//	m.Web.Append(auth.Session[models.User]{})
//
// Handlers then log users in with [Attempt] or [Login], read them with
// [User], and log them out with [Logout]. The [Authenticate] middleware keeps
// guests out of routes, and [Can] and [Authorize] check abilities, which are
// plain functions of the user:
//
//	func UpdatePost(post *models.Post) auth.Ability[models.User] {
//		return func(user *models.User) error {
//			return auth.Allow(user.ID == post.UserID)
//		}
//	}
//
//	if err := auth.Authorize(r, policies.UpdatePost(&post)); err != nil {
//		return web.Fail(err)
//	}
//
// The user type is a struct, usually a model, with an ID field, a Password
// field that holds the bcrypt hash, and a RememberToken field of type string
// or *string. Email verification reads Email and EmailVerifiedAt too.
package auth

import (
	"context"
	"fmt"
	"net/http"
	"reflect"

	"github.com/laravel/go-framework/web"
)

// guardKey is the context key of the request's [guard].
type guardKey struct{}

// actingKey is the context key of the user that [ActingAs] logs in.
type actingKey struct{}

// current is what the request's guard does for code that doesn't name the
// user type, such as middleware.
type current interface {
	userID(ctx context.Context) (string, error)
	attempt(ctx context.Context, login, password string, remember bool) error
	logout(ctx context.Context) error
	updatePassword(ctx context.Context, password string) error
	checkPassword(ctx context.Context, password string) (bool, error)
	emailVerified(ctx context.Context) (verified, loggedIn bool, err error)
}

// User returns the logged-in user, or nil for a guest:
//
//	user, err := auth.User[models.User](r)
//
// The error is a failure to load the user, such as a failed query. Laravel
// loads the user once per request, so every call returns a copy of the same
// user. User panics when no [Session] or [Via] middleware runs on the route
// for users of type U.
func User[U any](r *web.Request) (*U, error) {
	return guardOf[U](r.Context()).currentUser(r.Context())
}

// Check reports whether a user is logged in.
func Check(r *web.Request) (bool, error) {
	id, err := currentOf(r.Context()).userID(r.Context())

	return id != "", err
}

// ID returns the logged-in user's ID as text, or "" for a guest or a route
// without authentication. The Throttle middleware counts each user's
// requests by it.
func ID(r *web.Request) (string, error) {
	g, ok := find(r.Context())
	if !ok {
		return "", nil
	}

	return g.userID(r.Context())
}

// Authenticated returns nil when a user is logged in, or else
// [ErrUnauthenticated], which sends a guest to the login page. A form's
// Authorize method returns it to let any logged-in user submit the form:
//
//	func (UpdatePassword) Authorize(r *web.Request) error {
//		return auth.Authenticated(r)
//	}
func Authenticated(r *web.Request) error {
	ok, err := Check(r)
	if err != nil || ok {
		return err
	}

	return ErrUnauthenticated
}

// ErrUnauthenticated is the error for a guest on a page that needs a
// logged-in user. A request that expects JSON gets a 401. A browser goes to
// the route named login, when there is one, and the session remembers the
// page a GET request was for, so [RedirectIntended] can send the user back
// once they log in.
var ErrUnauthenticated error = unauthenticated{}

type unauthenticated struct{}

func (unauthenticated) Error() string   { return "Unauthenticated." }
func (unauthenticated) StatusCode() int { return http.StatusUnauthorized }

func (unauthenticated) Respond(r *web.Request) *web.Response {
	if r.ExpectsJSON() || !hasRoute(r, "login") {
		return nil
	}
	rememberIntended(r)

	return web.RedirectRoute("login")
}

// guardOf returns the request's guard for users of type U. It panics when
// there is none, or when it logs in users of another type, since either is
// a mistake in the program.
func guardOf[U any](ctx context.Context) *guard[U] {
	c, ok := find(ctx)
	if !ok {
		panic(fmt.Sprintf("auth: this route has no authentication for %s: append auth.Session[%[1]s]{} to the web middleware group, after StartSession, or protect the route with auth.Via", typeName[U]()))
	}
	g, ok := c.(*guard[U])
	if !ok {
		panic(fmt.Sprintf("auth: this route's authentication logs in %s, not %s", reflect.TypeOf(c).Elem().Name(), typeName[U]()))
	}

	return g
}

// currentOf returns the request's guard. It panics when there is none.
func currentOf(ctx context.Context) current {
	c, ok := find(ctx)
	if !ok {
		panic("auth: this route has no authentication: append auth.Session to the web middleware group, after StartSession, or protect the route with auth.Via")
	}

	return c
}

// find returns the request's guard: the one the middleware made, or else the
// one ActingAs made.
func find(ctx context.Context) (current, bool) {
	if c, ok := ctx.Value(guardKey{}).(current); ok {
		return c, true
	}
	c, ok := ctx.Value(actingKey{}).(current)

	return c, ok
}

// ActingAs returns a context in which user is logged in, without a session
// and without running a request guard. laraveltest's ActingAs uses it, so a
// test can send a request as a user:
//
//	client.ActingAs(&user).Get("/dashboard").AssertOK()
//
// No client can set a request's context, so this doesn't open a way in.
func ActingAs[U any](ctx context.Context, user *U) context.Context {
	return context.WithValue(ctx, actingKey{}, &guard[U]{preset: user, loaded: true, user: user})
}

// actingAs returns the user ActingAs logged in, when it's a U.
func actingAs[U any](ctx context.Context) (*U, bool) {
	g, ok := ctx.Value(actingKey{}).(*guard[U])
	if !ok {
		return nil, false
	}

	return g.preset, true
}

func typeName[U any]() string {
	return reflect.TypeFor[U]().String()
}
