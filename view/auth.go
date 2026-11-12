package view

import (
	"context"
	"io"
	"reflect"

	"github.com/a-h/templ"

	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/internal/authguard"
)

// Auth renders what it wraps only for a logged-in user:
//
//	@view.Auth() {
//		<a href={ view.Route(ctx, "dashboard") }>Dashboard</a>
//	}
func Auth() templ.Component {
	return when("Auth", func(ctx context.Context) (bool, error) { return loggedIn(ctx), nil })
}

// Guest renders what it wraps only for a guest:
//
//	@view.Guest() {
//		<a href={ view.Route(ctx, "login") }>Log in</a>
//	}
func Guest() templ.Component {
	return when("Guest", func(ctx context.Context) (bool, error) { return !loggedIn(ctx), nil })
}

// Can renders what it wraps only when the logged-in user may do what the
// ability decides, as auth.Can reports in a handler:
//
//	@view.Can(policies.UpdatePost(&post)) {
//		<a href={ view.Route(ctx, "posts.edit", "post", post.ID) }>Edit</a>
//	}
//
// An ability that fails, such as with a failed query, fails the render.
func Can[U any, A ~func(user *U) error](ability A) templ.Component {
	return when("Can", func(ctx context.Context) (bool, error) {
		return auth.Can(request(ctx, "Can"), ability)
	})
}

// Cannot renders what it wraps only when the logged-in user may not do what
// the ability decides.
func Cannot[U any, A ~func(user *U) error](ability A) templ.Component {
	return when("Cannot", func(ctx context.Context) (bool, error) {
		allowed, err := auth.Can(request(ctx, "Cannot"), ability)

		return !allowed, err
	})
}

// when renders the component's children when show reports true.
func when(helper string, show func(ctx context.Context) (bool, error)) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		request(ctx, helper)
		ok, err := show(ctx)
		if err != nil || !ok {
			return err
		}

		return templ.GetChildren(ctx).Render(templ.ClearChildren(ctx), w)
	})
}

// loggedIn reports whether the request has a logged-in user, without
// naming the user's type.
func loggedIn(ctx context.Context) bool {
	g := authguard.Find(ctx)
	if g == nil {
		return false
	}
	user := reflect.ValueOf(g.User())

	return user.IsValid() && !user.IsNil()
}
