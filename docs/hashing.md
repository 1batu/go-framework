# Hashing

- [Introduction](#introduction)
- [Configuration](#configuration)
- [Basic usage](#basic-usage)
    - [Hashing passwords](#hashing-passwords)
    - [Verifying that a password matches a hash](#verifying-that-a-password-matches-a-hash)
    - [Determining if a password needs to be rehashed](#determining-if-a-password-needs-to-be-rehashed)

<a name="introduction"></a>
## Introduction

The `hash` package hashes your users' passwords with bcrypt. Bcrypt is a great choice for passwords because you can tune how long a hash takes, and raise it as hardware gets faster. Slow is good when hashing passwords: the longer each guess takes, the longer an attacker needs to crack a stolen hash.

Most applications rarely call the package directly. [Authentication](authentication.md) checks passwords when users log in and hashes them when users change them. You'll hash a password yourself when you create a user, such as in a sign-up handler or a seeder.

<a name="configuration"></a>
## Configuration

`BCRYPT_ROUNDS` sets bcrypt's work factor. Each extra round doubles the time a hash takes. The default of `12` is fine for most applications:

```ini
BCRYPT_ROUNDS=12
```

Tests that use [`laraveltest.Config`](testing.md), as the skeleton's do, hash with 4 rounds to stay fast.

<a name="basic-usage"></a>
## Basic usage

<a name="hashing-passwords"></a>
### Hashing passwords

A handler hashes a password with the application's hasher, which `r.Hasher()` returns. Its `Make` method returns the hash to store in your users table. This sign-up handler hashes the password from its form and creates the user:

```go
package registrations

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type SignUp struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (SignUp) Rules() validation.Rules {
	return validation.Rules{
		"name":     {rule.Required, rule.Max(255)},
		"email":    {rule.Required, rule.Email},
		"password": {rule.Required, rule.Min(8), rule.Max(72), rule.Confirmed},
	}
}

func Store(r *web.Request) *web.Response {
	var form SignUp
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	hashed, err := r.Hasher().Make(form.Password)
	if err != nil {
		return web.Fail(err)
	}

	user := models.User{Name: form.Name, Email: form.Email, Password: hashed}
	if err := model.Create(r.Context(), r.DB(), &user); err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/login")
}
```

Code that runs outside a request, such as a [command](console.md), uses the application's hasher too: `app.Hasher().Make(password)`. A [seeder](seeding.md) receives only its transaction, so it may hash with a `hash.Hasher{}`, whose zero value uses the default 12 rounds.

<a name="password-length"></a>
#### Password length

Bcrypt uses only the first 72 bytes of a password, so `Make` refuses a longer one with `hash.ErrTooLong`, which responds with a `422`. Give your password fields `rule.Max(72)`, as above, so a long password fails validation instead, with a message on the field that you can show the user.

Keep the hash out of your pages and JSON responses by tagging the model's field `json:"-"`, as the skeleton's `User` does.

<a name="verifying-that-a-password-matches-a-hash"></a>
### Verifying that a password matches a hash

`hash.Check` verifies that a plain-text password, such as the one from your form, matches the user's stored hash. It returns `false` for a wrong password, and for a hash it can't read:

```go
import "github.com/laravel/go-framework/hash"

if hash.Check(form.Password, user.Password) {
	// The passwords match...
}
```

To log a user in, use [`auth.Attempt`](authentication.md#attempting-a-login) instead. It checks the password for you, and takes as long to fail whether or not the account exists.

<a name="determining-if-a-password-needs-to-be-rehashed"></a>
### Determining if a password needs to be rehashed

`NeedsRehash` tells you when a hash was made with different rounds from your configuration. Hash the password again right after `Check` accepts it, while you still have the plain text:

```go
import (
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/hash"
	"github.com/laravel/go-framework/model"
)

if hash.Check(form.Password, user.Password) {
	if r.Hasher().NeedsRehash(user.Password) {
		hashed, err := r.Hasher().Make(form.Password)
		if err != nil {
			return web.Fail(err)
		}
		if err := model.Update(r.Context(), r.DB(), &user, db.Values{"password": hashed}); err != nil {
			return web.Fail(err)
		}
	}

	// Log the user in...
}
```

`auth.Attempt` does this for you, so after you raise `BCRYPT_ROUNDS`, each user's hash upgrades the next time they log in. A new hash also logs the user out of their [other devices](authentication.md#changing-a-password), so raising the rounds logs each user out of their other devices once.
