# Email verification

- [Introduction](#introduction)
- [Setting up verification](#setting-up-verification)
- [Sending verification links](#sending-verification-links)
    - [Sending your own email](#sending-your-own-email)
- [Verifying the email](#verifying-the-email)
- [Requiring a verified email](#requiring-a-verified-email)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Many applications ask new users to prove that their email address is theirs before they use the whole site, such as before they may post or pay. Laravel signs the verification links, checks them when users open them, and keeps unverified users out of the routes you choose. Your application sends the email and provides the pages.

Before you start, set up [authentication](authentication.md), so users can log in.

<a name="setting-up-verification"></a>
## Setting up verification

Laravel reads the user's `Email` and `EmailVerifiedAt` fields. The skeleton's `User` has both, and its migration creates the nullable `email_verified_at` column. `auth.ModelUsers`, which the session middleware uses unless you give it users of your own, sets the column when a user verifies. If you [wrote your own users](authentication.md#choosing-who-can-log-in) by embedding `ModelUsers`, they store verifications already.

Verification needs four routes. Name the notice page `verification.notice` and the link's handler `verification.verify`, since Laravel sends users to them, and put them behind `Authenticate`, since only a logged-in user can verify:

```go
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
mailer := r.Mailer()
err = auth.SendVerificationLinkWith(r, user, func(ctx context.Context, user *models.User, link string) error {
	return mailer.To(user).Send(ctx, mails.VerifyEmail{Link: link})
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

<a name="testing"></a>
## Testing

To test a page for verified users, give the test's user an `EmailVerifiedAt` and send the request with [`ActingAs`](authentication.md#testing):

```go
now := time.Now()
user := models.User{Name: "Taylor", Email: "taylor@laravel.com", EmailVerifiedAt: &now}
if err := model.Create(t.Context(), client.DB(), &user); err != nil {
	t.Fatal(err)
}

client.ActingAs(&user).Get("/billing").AssertOK()
```

To test the link itself, give your application a [mail fake](mail.md#testing) named `emails`, send the link, and request the URL of the `auth.VerificationEmail` the fake recorded as queued, as the same user:

```go
client.ActingAs(&user).Post("/email/verification-notification", nil)

sent := emails.Queued[auth.VerificationEmail]()
if len(sent) != 1 {
	t.Fatalf("queued %d verification emails, want one", len(sent))
}
link, _ := url.Parse(sent[0].Mailable.URL)

client.ActingAs(&user).Get(link.RequestURI()).AssertRedirect("/dashboard")
```
