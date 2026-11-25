package auth

import (
	"cmp"
	"context"
	"errors"
	"net/http"
)

// An Ability decides whether a user may do something, such as update a
// post. It returns nil to allow it, a denial from [Deny] or [Allow] to deny
// it, or another error, such as a failed query, which fails the request
// rather than denying it. A guest is denied without the ability running.
//
// Write a policy as functions that return abilities, taking the records the
// decision needs:
//
//	func UpdatePost(post *models.Post) auth.Ability[models.User] {
//		return func(user *models.User) error {
//			if user.ID != post.UserID {
//				return auth.Deny("You do not own this post.")
//			}
//
//			return nil
//		}
//	}
type Ability[U any] func(user *U) error

// Allowed reports whether the logged-in user may do what a decides, as
// [Can] does. A view's can and cannot call it.
func (a Ability[U]) Allowed(ctx context.Context) (bool, error) {
	return Can(ctx, a)
}

// A GuestAbility is an [Ability] that decides for guests too, whom it
// receives as nil.
//
//	func ViewPost(post *models.Post) auth.GuestAbility[models.User] {
//		return func(user *models.User) error {
//			return auth.Allow(post.Published || user != nil && user.ID == post.UserID)
//		}
//	}
type GuestAbility[U any] func(user *U) error

// Allowed reports whether the logged-in user, or a guest, may do what a
// decides, as [Can] does. A view's can and cannot call it.
func (a GuestAbility[U]) Allowed(ctx context.Context) (bool, error) {
	return Can(ctx, a)
}

// A Denial is an ability's answer that the user may not act. It responds
// with its status, a 403 unless [DenyAsNotFound] or [DenyWithStatus] chose
// another.
type Denial struct {
	Status int
	// Message is shown to the user. Empty shows the status's text.
	Message string
}

func (d *Denial) Error() string {
	return cmp.Or(d.Message, http.StatusText(d.Status))
}

// StatusCode returns the denial's status.
func (d *Denial) StatusCode() int {
	return d.Status
}

// unauthorized is the message of a denial without one of its own.
const unauthorized = "This action is unauthorized."

// Allow returns nil when allowed is true, and otherwise a 403 denial with
// the message "This action is unauthorized."
func Allow(allowed bool) error {
	if allowed {
		return nil
	}

	return &Denial{Status: http.StatusForbidden, Message: unauthorized}
}

// Deny returns a 403 denial that tells the user why.
func Deny(message string) error {
	return &Denial{Status: http.StatusForbidden, Message: message}
}

// DenyAsNotFound returns a denial that responds with a 404, as though the
// record didn't exist, to hide it from users who shouldn't know about it.
func DenyAsNotFound() error {
	return DenyWithStatus(http.StatusNotFound)
}

// DenyWithStatus returns a denial that responds with status and its text.
func DenyWithStatus(status int) error {
	return &Denial{Status: status}
}

// Can reports whether the logged-in user may do what ability decides:
//
//	canDelete, err := auth.Can(r, policies.DeletePost(&post))
//
// A guest may only do what a [GuestAbility] allows. The error is a failure,
// such as a failed query, never a denial. Like [User], it reads the user
// from ctx, so code below the handler may check abilities too.
func Can[U any, A ~func(user *U) error](ctx context.Context, ability A) (bool, error) {
	err := Authorize(ctx, ability)

	return allowed(err)
}

// Authorize returns nil when the logged-in user may do what ability
// decides, and otherwise the denial, which responds with a 403 and its
// message:
//
//	if err := auth.Authorize(r, policies.UpdatePost(&post)); err != nil {
//		return web.Fail(err)
//	}
//
// Like [User], it reads the user from ctx.
func Authorize[U any, A ~func(user *U) error](ctx context.Context, ability A) error {
	return decide(User[U](ctx), ability)
}

// Allows reports whether user may do what ability decides, for a user other
// than the logged-in one, or for another type that a policy checks, such as
// a team. A nil user is a guest.
func Allows[U any, A ~func(user *U) error](user *U, ability A) (bool, error) {
	return allowed(decide(user, ability))
}

// AuthorizeFor returns nil when user may do what ability decides, and
// otherwise the denial, which responds with a 403 and its message. Use it
// for a user other than the logged-in one, or for another type that a
// policy checks, such as a team. A nil user is a guest.
func AuthorizeFor[U any, A ~func(user *U) error](user *U, ability A) error {
	return decide(user, ability)
}

// decide runs the ability for user. A guest is denied unless the ability is
// a GuestAbility.
func decide[U any, A ~func(user *U) error](user *U, ability A) error {
	if _, guests := any(ability).(GuestAbility[U]); user == nil && !guests {
		return Allow(false)
	}

	return ability(user)
}

// allowed splits an ability's error into whether it allowed the action and
// a failure.
func allowed(err error) (bool, error) {
	var denial *Denial
	if errors.As(err, &denial) {
		return false, nil
	}

	return err == nil, err
}
