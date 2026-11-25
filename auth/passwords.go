package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"time"

	"github.com/laravel/go-framework/cache"
	"github.com/laravel/go-framework/internal/scope"
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/web"
)

const (
	// resetLifetime is how long a password reset token works.
	resetLifetime = time.Hour
	// resendWindow is how long a user waits before asking for another link.
	resendWindow = time.Minute
	invalidReset = "This password reset token is invalid."
)

// resetEntry is what the cache keeps of a user's reset token: a signature of
// the token and the email, never the token itself.
type resetEntry struct {
	Signature string `json:"signature"`
	Created   int64  `json:"created"`
}

// SendResetLink emails a [ResetPasswordEmail] to the user who logs in with
// email, with a link to the route named password.reset that works for 60
// minutes:
//
//	err := auth.SendResetLink[models.User](r, form.Email)
//
// The route takes a {token} parameter, without which the application fails
// to start, and the link puts the email in the query string. The email is queued to the user's MailAddress through the
// application's mailer, so a worker sends it and the request doesn't wait
// for the mail provider.
//
// When no user has the email, SendResetLink sends nothing and returns nil,
// so the response doesn't tell anyone who has an account. A user who asks
// again within a minute of their last link gets nothing, and otherwise a new
// link replaces the old one. When the email can't be queued, the token is
// forgotten, so the user may ask again at once.
//
// The token lives in the application's cache, so servers that share a
// cache share tokens. To send an email of your own, use [SendResetLinkWith].
func SendResetLink[U any, P interface {
	*U
	mail.Recipient
}](r *web.Request, email string) error {
	return SendResetLinkWith(r, email, func(ctx context.Context, user *U, link string) error {
		return mail.To(P(user)).Queue(ctx, ResetPasswordEmail{URL: link})
	})
}

// SendResetLinkWith is [SendResetLink] with an email of your own: it calls
// send with the user and the link, in place of sending a
// [ResetPasswordEmail]:
//
//	err := auth.SendResetLinkWith(r, form.Email, func(ctx context.Context, user *models.User, link string) error {
//		return mail.To(user).Send(ctx, mails.ResetPassword{Link: link})
//	})
//
// It sends nothing in the cases SendResetLink describes, and when send
// fails, the token is forgotten.
func SendResetLinkWith[U any](r *web.Request, email string, send func(ctx context.Context, user *U, link string) error) error {
	ctx := r.Context()
	g := guardOf[U](ctx)
	user, err := g.users.FindForLogin(ctx, email)
	if err != nil || user == nil {
		return err
	}

	key := resetKey(user)
	entry, ok, err := cache.Get[resetEntry](ctx, key)
	if err != nil {
		return err
	}
	if ok && scope.Now(ctx).Sub(time.UnixMilli(entry.Created)) < resendWindow {
		return nil
	}

	token := resetToken()
	link, err := urls.Route(r, "password.reset", "token", token, "email", email)
	if err != nil {
		return err
	}
	if err := cache.Put(ctx, key, resetEntry{Signature: sign(g.keys[0], token+"\n"+email), Created: scope.Now(ctx).UnixMilli()}, resetLifetime); err != nil {
		return err
	}

	if err := send(ctx, user, link); err != nil {
		if forget := cache.Forget(ctx, key); forget != nil {
			r.Report(forget)
		}

		return err
	}

	return nil
}

// A ResetPasswordEmail is the email that [SendResetLink] sends: a button
// that opens URL, the link to the reset page, and how long the link works.
// To send it with a link of your own, pass it to the mailer in
// [SendResetLinkWith]'s send function.
type ResetPasswordEmail struct {
	URL string
}

// Build returns the email, with the subject "Reset your password".
func (m ResetPasswordEmail) Build() mail.Message {
	return mail.Message{Subject: "Reset your password", View: "auth::reset-password", Data: linkEmail{URL: m.URL, Minutes: int(resetLifetime.Minutes())}}
}

// ValidateResetToken returns the user that a password reset link's email
// and token belong to, or nil when the token is wrong or has expired. It
// leaves the token working, so the reset page can tell the user that a link
// has expired before they type a new password.
func ValidateResetToken[U any](r *web.Request, email, token string) (*U, error) {
	user, _, err := validReset[U](r, email, token)

	return user, err
}

// ResetPassword checks a password reset link's email and token, stores the
// new password, and returns the user. A token works once. A wrong or expired
// token is a [*web.InputError] with "This password reset token is
// invalid." on the email field. The reset logs the user out on every
// device. It doesn't log them in: pass the user to [Login] to do that.
func ResetPassword[U any](r *web.Request, email, token, password string) (*U, error) {
	ctx := r.Context()
	g := guardOf[U](ctx)
	user, entry, err := validReset[U](r, email, token)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, invalidResetError()
	}
	hashed, err := g.hasher.Make(password)
	if err != nil {
		return nil, err
	}

	// Of the requests that checked the token, only the one that spends it
	// goes on.
	spent, err := cache.CompareAndSwap(ctx, resetKey(user), entry, resetEntry{}, resendWindow)
	if err != nil {
		return nil, err
	}
	if !spent {
		return nil, invalidResetError()
	}

	if err := g.users.UpdatePassword(ctx, user, hashed); err != nil {
		return nil, err
	}
	fresh, err := g.users.Find(ctx, fieldsOf(user).id())
	if err != nil {
		return nil, err
	}
	if fresh == nil {
		return nil, invalidResetError()
	}
	if r.HasSession() {
		r.Session().DestroyOtherSessions(fieldsOf(fresh).id())
	}

	return fresh, nil
}

// validReset returns the user the email and token belong to, with the
// cache's entry for the token, or nil.
func validReset[U any](r *web.Request, email, token string) (*U, resetEntry, error) {
	ctx := r.Context()
	g := guardOf[U](ctx)
	user, err := g.users.FindForLogin(ctx, email)
	if err != nil || user == nil {
		return nil, resetEntry{}, err
	}
	entry, ok, err := cache.Get[resetEntry](ctx, resetKey(user))
	if err != nil || !ok || entry.Signature == "" {
		return nil, resetEntry{}, err
	}

	for _, key := range g.keys {
		if sign(key, token+"\n"+email) == entry.Signature {
			return user, entry, nil
		}
	}

	return nil, resetEntry{}, nil
}

func resetKey[U any](user *U) string {
	return "password_reset:web:" + fieldsOf(user).id()
}

func resetToken() string {
	bytes := make([]byte, 32)
	rand.Read(bytes)

	return base64.RawURLEncoding.EncodeToString(bytes)
}

func invalidResetError() error {
	return &web.InputError{Fields: validation.Errors{{Field: "email", Messages: []string{invalidReset}}}}
}
