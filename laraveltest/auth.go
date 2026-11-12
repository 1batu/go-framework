package laraveltest

import (
	"context"

	"github.com/laravel/go-framework/auth"
)

// ActingAs returns a client whose requests are sent as user, logged in
// without a password, a session, or the route's request guard:
//
//	client.ActingAs(&user).Get("/dashboard").AssertOK()
//
// It shares its cookies with c. On routes that run auth.Session, the
// session's operations still work, so the user can log out.
func (c *Client) ActingAs[U any](user *U) *Client {
	clone := *c
	clone.Client = c.Client.WithContext(func(ctx context.Context) context.Context {
		return auth.ActingAs(ctx, user)
	})

	return &clone
}
