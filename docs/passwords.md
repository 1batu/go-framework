# Resetting passwords

- [Introduction](#introduction)
- [Preparing your application](#preparing-your-application)
- [Routing](#routing)
- [Sending reset links](#sending-reset-links)
- [Resetting the password](#resetting-the-password)
    - [Logging the user in after a reset](#logging-the-user-in-after-a-reset)
    - [Checking a link before showing the form](#checking-a-link-before-showing-the-form)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Most web applications let users reset a forgotten password. A user asks for a reset link, opens the email, and picks a new password. Laravel makes and checks the reset tokens and saves the new password, so your application provides the routes, the forms, and the email.

Before you start, set up [authentication](authentication.md), so users can log in.

<a name="preparing-your-application"></a>
## Preparing your application

Laravel keeps reset tokens in your [cache](cache.md). When you run more than one server, use a store that every server shares, such as `database`, not `memory`.

Reset links start with the request's host. In production, answer only requests for the host in your `APP_URL`, as [trusted hosts](middleware.md) do, so a forged `Host` header can't point a link at another site.

<a name="routing"></a>
## Routing

A reset needs four routes: two to show the forgot password form and send the link, and two to show the reset form and save the new password. Add them to your `web` routes, behind `RedirectIfAuthenticated`, which sends a user who is already logged in to their home page instead. Name the reset form's route `password.reset`, since the links point to it:

```go
route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
	route.Get("/forgot-password", passwords.ShowForgotPassword)
	route.Post("/forgot-password", passwords.SendResetLink).
		Middleware(middleware.Throttle{Limit: rate.PerMinute(6)})
	route.Get("/reset-password/{token}", passwords.ShowResetPassword).Name("password.reset")
	route.Post("/reset-password", passwords.ResetPassword)
})
```

The throttle on `POST /forgot-password` matters. Laravel ignores repeat requests for the same user, but without a limit one client could send reset emails to thousands of addresses.

The rest of this page writes those four handlers, in a `passwords` package of your own.

<a name="sending-reset-links"></a>
## Sending reset links

The forgot password page shows a form with an `email` field. When the user submits it, validate the email and pass it to `auth.SendResetLink`, with a function that emails the user their link:

```go
package passwords

import (
	"context"

	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/inertia"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/mails"
	"app/models"
)

type ForgotPassword struct {
	Email string `json:"email"`
}

func (ForgotPassword) Rules() validation.Rules {
	return validation.Rules{"email": {rule.Required, rule.Email}}
}

func ShowForgotPassword(r *web.Request) *web.Response {
	return inertia.Render("auth/ForgotPassword", nil)
}

func SendResetLink(r *web.Request) *web.Response {
	var form ForgotPassword
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	mailer := r.Mailer()
	err := auth.SendResetLink(r, form.Email, func(ctx context.Context, user *models.User, link string) error {
		return mailer.To(user).Send(ctx, mails.ResetPassword{Link: link})
	})
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "If that email has an account, we've sent it a reset link.")

	return web.Back()
}
```

Inertia pages receive flashed messages in their `flash` field, as [Flash data](inertia.md#flash-data) describes, so the handler flashes its status with `inertia.Flash` before it redirects.

The function sends the email with your [mailer](mail.md), so your `User` model needs the `MailAddress` method that [Recipients](mail.md#recipients) shows. `mails.ResetPassword` is a [mailable](mail.md#writing-mailables) of your own. A text email with the link is enough to start:

```go
// mails/reset_password.go
package mails

import "github.com/laravel/go-framework/mail"

type ResetPassword struct {
	Link string
}

func (m ResetPassword) Build() mail.Message {
	return mail.Message{Subject: "Reset your password", Text: "Reset your password by opening this link: " + m.Link}
}
```

The link opens your `password.reset` route, with the token in its `{token}` parameter and the email in the query string, as in `https://acme.test/reset-password/4Fq…?email=taylor%40laravel.com`. It works once, for 60 minutes. An error your function returns, such as a mail provider that's down, fails the request and forgets the token.

When no user has the email, `SendResetLink` doesn't call your function and returns `nil`, so the response doesn't tell anyone who has an account. Word your status message the same way. If the user asks again within a minute of their last link, `SendResetLink` sends nothing. Otherwise, the new link replaces their previous one.

The link resets the user's password, so keep it out of your logs.

<a name="resetting-the-password"></a>
## Resetting the password

The reset page shows a form with the email, a new password and its confirmation, and the token in a hidden field. When the user submits it, pass the form's values to `auth.ResetPassword`:

```go
type ResetPassword struct {
	Token    string `json:"token"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (ResetPassword) Rules() validation.Rules {
	return validation.Rules{
		"token":    {rule.Required},
		"email":    {rule.Required, rule.Email},
		"password": {rule.Required, rule.Min(8), rule.Max(72), rule.Confirmed},
	}
}

func ShowResetPassword(r *web.Request) *web.Response {
	return inertia.Render("auth/ResetPassword", inertia.Props{
		"token": r.PathValue("token"),
		"email": r.URL.Query().Get("email"),
	})
}

func ResetPassword(r *web.Request) *web.Response {
	var form ResetPassword
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	if _, err := auth.ResetPassword[models.User](r, form.Email, form.Token, form.Password); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "Your password has been reset.")

	return web.RedirectRoute("login")
}
```

Make the email field read-only, with `autocomplete="username"`, so a password manager saves the new password for that account.

`ResetPassword` checks the token, stores the new password, and returns the user. When the token is wrong, has expired, or was used already, it returns a validation error, with "This password reset token is invalid." on the `email` field, so show that field's errors. Like [changing a password](authentication.md#changing-a-password), a reset logs the user out on every device.

<a name="logging-the-user-in-after-a-reset"></a>
### Logging the user in after a reset

`ResetPassword` doesn't log the user in. To log them in instead of sending them to the login page, pass the user it returns to `auth.Login`:

```go
user, err := auth.ResetPassword[models.User](r, form.Email, form.Token, form.Password)
if err != nil {
	return web.Fail(err)
}

if err := auth.Login(r, user, false); err != nil {
	return web.Fail(err)
}

return web.RedirectRoute("dashboard")
```

<a name="checking-a-link-before-showing-the-form"></a>
### Checking a link before showing the form

A user may open a link that has expired, or one they already used. To tell them before they type a new password, check the link with `auth.ValidateResetToken` on the reset page. It returns the user the token belongs to, or nil, and leaves the token working:

```go
func ShowResetPassword(r *web.Request) *web.Response {
	token, email := r.PathValue("token"), r.URL.Query().Get("email")

	user, err := auth.ValidateResetToken[models.User](r, email, token)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		return inertia.Render("auth/ResetLinkExpired", nil)
	}

	return inertia.Render("auth/ResetPassword", inertia.Props{"token": token, "email": email})
}
```

<a name="testing"></a>
## Testing

To test the whole flow, give your application's handler a way to record the link instead of sending it, such as a fake of your mail code, then post the email, read the token from the link, and post the reset form. The test client's database and cache start empty for each test, so tokens from one test never reach another.
