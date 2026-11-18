# Email verification

- [Introduction](#introduction)
- [Setting up verification](#setting-up-verification)
- [Sending verification links](#sending-verification-links)
    - [Sending your own email](#sending-your-own-email)
- [Verifying the email](#verifying-the-email)
- [Requiring a verified email](#requiring-a-verified-email)
- [Changing a user's email](#changing-the-email)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Many applications ask new users to prove that their email address is theirs before they use the whole site, such as before they may post or pay. Laravel emails users a signed verification link, checks the link when they open it, and keeps unverified users out of the routes you choose. Your application provides the routes and the pages.

Before you start, set up [authentication](authentication.md), so users can log in.

<a name="setting-up-verification"></a>
## Setting up verification

Laravel reads the user's `Email` and `EmailVerifiedAt` fields. The skeleton's `User` has both, and its migration creates the nullable `email_verified_at` column. Laravel sets the column when a user verifies. If you [wrote your own users](authentication.md#choosing-who-can-log-in) by embedding `auth.ModelUsers`, they store verifications already.

Verification needs three routes, in your `routes/web.go`. Name the notice page `verification.notice` and the link's handler `verification.verify`, since Laravel sends users to them, and put them behind `Authenticate`, since only a logged-in user can verify:

```go
import (
	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/middleware"
	"github.com/laravel/go-framework/rate"
	"github.com/laravel/go-framework/routing"

	"app/handlers/verification"
)

route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
	route.Get("/email/verify", verification.Notice).Name("verification.notice")
	route.Get("/email/verify/{id}/{hash}", verification.Verify).Name("verification.verify")
	route.Post("/email/verification-notification", verification.Send).
		Middleware(middleware.Throttle{Limit: rate.PerMinute(6)})
})
```

The link's route needs the `{id}` and `{hash}` parameters. The throttle keeps one user from sending themselves thousands of emails.

<a name="sending-verification-links"></a>
## Sending verification links

Send the first link right after a user signs up, and let them ask for another from the notice page. `auth.SendVerificationLink` emails the user a signed link, unless they have verified already:

```go
package verification

import (
	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/inertia"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Notice(r *web.Request) *web.Response {
	return inertia.Render("auth/VerifyEmail", nil)
}

func Send(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if err := auth.SendVerificationLink(r, user); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "We've sent you a new verification link.")

	return web.Back()
}
```

Inertia pages receive flashed messages in their `flash` field, as [Flash data](inertia.md#flash-data) describes, so the handler flashes its status with `inertia.Flash` before it redirects.

`SendVerificationLink` sends Laravel's verification email through your [mailer](mail.md), with your application's name, a **Verify email address** button, and the link for mail clients where the button doesn't work. It goes to the address that your `User` model's `MailAddress` method returns, which the skeleton's model has. `SendVerificationLink` [queues](queues.md) the email, so the request doesn't wait for your mail provider, and a worker sends it.

The link works for 60 minutes, and stops working if the user changes their email address.

<a name="sending-your-own-email"></a>
### Sending your own email

To send an email of your own, call `auth.SendVerificationLinkWith`. It takes a function that receives the user and their link, and skips a user who has verified already, as `SendVerificationLink` does:

```go
err := auth.SendVerificationLinkWith(r, user, func(ctx context.Context, user *models.User, link string) error {
	return mail.To(user).Send(ctx, mails.VerifyEmail{Link: link})
})
```

`mails.VerifyEmail` is a [mailable](mail.md#writing-mailables) of your own, with the link in a field. To put the link in another email without the check, such as a welcome email, call `auth.VerificationLink(r, user)`.

<a name="verifying-the-email"></a>
## Verifying the email

The link opens your `verification.verify` route. Call `auth.VerifyEmail` in its handler. It checks the link's signature and that the link belongs to the logged-in user, marks the email as verified, and returns the user:

```go
func Verify(r *web.Request) *web.Response {
	if _, err := auth.VerifyEmail[models.User](r); err != nil {
		return web.Fail(err)
	}

	return auth.RedirectIntended("/dashboard")
}
```

A link that has expired, was changed, or belongs to another user gets a `403`. A guest who opens the link goes to the login page first, and [`RedirectIntended`](authentication.md#attempting-a-login) brings them back to the link once they log in.

<a name="requiring-a-verified-email"></a>
## Requiring a verified email

The `auth.EnsureEmailIsVerified` middleware keeps out users who haven't verified their email. Put it after `Authenticate`:

```go
route.Middleware(auth.Authenticate{}, auth.EnsureEmailIsVerified{}).Group(func(route *routing.Router) {
	route.Get("/billing", billing.Show)
})
```

An unverified user goes to your `verification.notice` page, and the session remembers the page they asked for, so `Verify` above can send them back to it. A request that expects JSON gets a `403` with "Your email address is not verified."

<a name="changing-the-email"></a>
## Changing a user's email

A new address needs verifying too. When a user changes their email, clear `email_verified_at` in the same update, then send a link to the new address:

```go
package profile

import (
	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type UpdateEmail struct {
	Email string `json:"email"`
}

func (UpdateEmail) Rules(r *web.Request) (validation.Rules, error) {
	return validation.Rules{
		"email": {rule.Required, rule.Email, rule.Unique("users", "email").Ignore(r.User[models.User]().ID)},
	}, nil
}

func UpdateEmailAddress(r *web.Request) *web.Response {
	var form UpdateEmail
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	user := r.User[models.User]()
	if err := model.Update(r, user, db.Values{"email": form.Email, "email_verified_at": nil}); err != nil {
		return web.Fail(err)
	}
	if err := auth.SendVerificationLink(r, user); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

`model.Update` sets the user's `Email` and `EmailVerifiedAt` fields to what it stored, so `SendVerificationLink` sees an unverified user and sends the link to the new address. Links sent to the old address stop working, because each link works only while the user still has the address it was sent to.

<a name="testing"></a>
## Testing

The skeleton's [`User` factory](factories.md) creates users who have verified their email, so a test of a page for verified users sends its request with [`ActingAs`](authentication.md#testing). The `factories.Unverified` state creates a user who hasn't. To test the link itself, give your application a [mail fake](mail.md#testing), send the link, and request the URL of the `auth.VerificationEmail` that the fake recorded as queued, as the same user:

```go
package feature_test

import (
	"net/url"
	"testing"

	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/mailtest"

	"app/database/factories"
	"app/tests"
)

func TestOnlyVerifiedUsersSeeBilling(t *testing.T) {
	client := tests.New(t, laraveltest.RefreshDatabase)
	verified := client.Create(factories.User)
	unverified := client.Create(factories.User, factories.Unverified)

	client.ActingAs(&verified).Get("/billing").AssertOK()
	client.ActingAs(&unverified).Get("/billing").AssertRedirect("/email/verify")
}

func TestUsersVerifyTheirEmailFromTheLink(t *testing.T) {
	emails := mailtest.New(t)
	client := tests.New(t, laraveltest.RefreshDatabase, emails)
	user := client.Create(factories.User, factories.Unverified)

	client.ActingAs(&user).Post("/email/verification-notification", nil)

	sent := emails.Queued[auth.VerificationEmail]()
	if len(sent) != 1 {
		t.Fatalf("queued %d verification emails, want one", len(sent))
	}
	link, _ := url.Parse(sent[0].Mailable.URL)

	client.ActingAs(&user).Get(link.RequestURI()).AssertRedirect("/dashboard")
}
```
