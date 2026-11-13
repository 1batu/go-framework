# Encryption

- [Introduction](#introduction)
- [Configuration](#configuration)
    - [Rotating your encryption key](#rotating-your-encryption-key)
- [Encrypting model columns](#encrypting-model-columns)
    - [Lists and structs](#encrypted-lists-and-structs)
    - [Querying encrypted columns](#querying-encrypted-columns)
    - [Re-encrypting columns with a new key](#re-encrypting-columns)
- [Using the encrypter](#using-the-encrypter)
    - [Encrypting a value](#encrypting-a-value)
    - [Decrypting a value](#decrypting-a-value)
    - [Encrypting other types](#encrypting-other-types)
    - [Outside a handler](#outside-a-handler)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Sometimes you need to store a secret that you'll read back later, such as a user's API token for another service. A hash won't do, because you can't get the value back from it. The `crypt` package encrypts values with AES-256 and signs each one with a message authentication code (MAC), so a value that someone has changed fails to decrypt.

Laravel also uses the encrypter for your [cookies](cookies.md#cookies-and-encryption), including the session cookie, so your application depends on it even if you never call the package yourself.

<a name="configuration"></a>
## Configuration

The encrypter uses the key in the `APP_KEY` variable of your `.env` file. You set it when you [installed](installation.md) your application, by running the `key:generate` command, which writes a secure random key:

```shell
go run . key:generate
```

Keep the key secret. Anyone who has it can read your encrypted values, forge your cookies, and create [signed URLs](urls.md#signed-urls) that your application trusts.

The default cipher, AES-256-CBC, is fine for most applications. You may choose `AES-128-CBC`, `AES-128-GCM`, or `AES-256-GCM` with `APP_CIPHER`. Set it before you generate your key, because the AES-128 ciphers take a shorter key. Changing the cipher later makes everything you've encrypted unreadable, even with your old keys in `APP_PREVIOUS_KEYS`.

<a name="rotating-your-encryption-key"></a>
### Rotating your encryption key

If you change your application's key, every encrypted cookie becomes unreadable, including the session cookie, so all your visitors lose their sessions. Anything else you encrypted with the old key can't be decrypted either.

To avoid this, list your old keys in `APP_PREVIOUS_KEYS`, separated by commas, exactly as they were set in `APP_KEY`:

```ini
APP_KEY=base64:J63qRTDLub5NuZvP+kb8YIorGS6qFYHKVo6u7179stY=
APP_PREVIOUS_KEYS=base64:2nLsGFGzyoae2ax3EF2Lyq/hH6QghBGLIq5uL+Gp8/w=
```

Laravel always encrypts with the current key. To decrypt, it tries the current key first, then each previous key, so your visitors keep their sessions and the signed URLs you've already sent keep working.

To rotate the key, copy the current `APP_KEY` into `APP_PREVIOUS_KEYS`, then generate a new key. `key:generate` refuses to replace a key that's already set, so pass `--force`:

```shell
go run . key:generate --force
```

Values you stored in your database stay encrypted with the old key until you encrypt them again, so keep a previous key for as long as you have data encrypted with it. A command can [re-encrypt your model columns](#re-encrypting-columns) with the new key.

<a name="encrypting-model-columns"></a>
## Encrypting model columns

Most secrets an application stores live in a [model](models.md), such as the API token a user pastes into a settings page. Declare the field as a `crypt.Encrypted[string]`, and Laravel encrypts the value whenever a create or an update writes it, and decrypts it whenever a query reads the model. Your code works with the plain value, and the database holds only ciphertext.

Ciphertext is longer than the value it encrypts, and its length varies, so give the column a `text` type in its migration, such as `table.Text("github_token").Nullable()`. Then declare the field on the model. A pointer holds a nullable column, so a user without a token has a `nil` field:

```go
package models

import (
	"time"

	"github.com/laravel/go-framework/crypt"
)

type User struct {
	ID          int64                    `json:"id"`
	Name        string                   `json:"name"`
	Email       string                   `json:"email"`
	GitHubToken *crypt.Encrypted[string] `json:"-"`
	CreatedAt   time.Time                `json:"created_at"`
	UpdatedAt   time.Time                `json:"updated_at"`
}
```

Like a [password hash](hashing.md), an encrypted value stays on the server, so tag the field `json:"-"`. An `Encrypted` value refuses to encode as JSON, so a page or a JSON response that includes the model fails with an error until you add the tag, and the token never reaches the browser. It also prints as `Encrypted([redacted])`, so a log line doesn't show it.

A create or an update takes the plain value. This handler stores the token from a settings form for the logged-in user:

```go
package settings

import (
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type GitHubToken struct {
	Token string `json:"token"`
}

func (GitHubToken) Rules() validation.Rules {
	return validation.Rules{"token": {rule.Required}}
}

func StoreGitHubToken(r *web.Request) *web.Response {
	var form GitHubToken
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	user := r.User[models.User]()
	if err := model.Update(r.Context(), r.DB(), user, db.Values{"github_token": form.Token}); err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/settings")
}
```

A loaded model holds the decrypted value in the field's `Value`. This handler calls GitHub's API with the token through the [HTTP client](http-client.md):

```go
func Repositories(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if user.GitHubToken == nil {
		return web.Redirect("/settings")
	}

	res, err := r.HTTP().Token(user.GitHubToken.Value).Get(r.Context(), "https://api.github.com/user/repos")
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(res.Text())
}
```

To set the field yourself, such as before `model.Create` or `model.Save`, assign an `Encrypted` that holds the plain value, as in `user.GitHubToken = &crypt.Encrypted[string]{Value: token}`. Queries that you write with `r.DB().Table` or raw SQL encrypt and decrypt an `Encrypted` the same way.

Loading decrypts with your current key, then with each key in `APP_PREVIOUS_KEYS`. When no key decrypts a value, such as one you encrypted with a key you no longer have, the query fails with an error that names the column. To handle that case yourself, store the column as a `string` and use [the encrypter](#using-the-encrypter) instead.

<a name="encrypted-lists-and-structs"></a>
### Lists and structs

An `Encrypted` of any other type, such as a slice, a map, or a struct, encrypts its JSON. This field holds a user's two-factor recovery codes:

```go
RecoveryCodes *crypt.Encrypted[[]string] `json:"-"`
```

A create or an update takes the plain slice, as in `db.Values{"recovery_codes": codes}`, and `len(user.RecoveryCodes.Value)` counts the codes the user has left.

A struct of your own encrypts the same way, through the `json` tags of its fields. Here, a project in your `models` package stores the URL and the signing secret of a webhook that it calls after each deployment:

```go
type DeployHook struct {
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

type Project struct {
	ID         int64                        `json:"id"`
	Name       string                       `json:"name"`
	DeployHook *crypt.Encrypted[DeployHook] `json:"-"`
}
```

A handler that has found the project and validated its form stores the hook as it would store any other value:

```go
hook := models.DeployHook{URL: form.URL, Secret: form.Secret}

err := model.Update(r.Context(), r.DB(), &project, db.Values{"deploy_hook": hook})
```

<a name="querying-encrypted-columns"></a>
### Querying encrypted columns

The database can't find a row by an encrypted value, because each encryption of the same value gives a different ciphertext. A condition such as `Where("github_token", "=", token)` compares the plain token with ciphertext and matches no row. `WhereNull` and `WhereNotNull` still work. When you need to look a row up by a secret, such as an API key a client sends, store a [hash](hashing.md) of it in another column and query that.

<a name="re-encrypting-columns"></a>
### Re-encrypting columns with a new key

After you [rotate your key](#rotating-your-encryption-key), the values in your database stay encrypted with the old key until something writes them again. Every write encrypts with the current key, and `UsesPreviousKey` tells you which values need it, so a [command](console.md) can move every token to the new key before you remove the old one from `APP_PREVIOUS_KEYS`:

```go
package commands

import (
	"context"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"

	"app/models"
)

// ReencryptTokens encrypts every GitHub token with the current key.
type ReencryptTokens struct{}

func (*ReencryptTokens) Name() string        { return "users:reencrypt-tokens" }
func (*ReencryptTokens) Description() string { return "Encrypt every GitHub token with the current key" }

func (*ReencryptTokens) Run(ctx context.Context, app *laravel.App, c *console.Console) error {
	users := model.Query[models.User](app.DB()).WhereNotNull("github_token")

	for user, err := range users.LazyByID(ctx, 100) {
		if err != nil {
			return err
		}
		if !user.GitHubToken.UsesPreviousKey() {
			continue
		}

		if err := model.Update(ctx, app.DB(), &user, db.Values{"github_token": user.GitHubToken}); err != nil {
			return err
		}
	}

	c.Success("Tokens re-encrypted.")

	return nil
}
```

<a name="using-the-encrypter"></a>
## Using the encrypter

A model column is best stored as an [`Encrypted` field](#encrypting-model-columns). For anything else, such as a value in a link or a column your own SQL reads, use the encrypter.

<a name="encrypting-a-value"></a>
### Encrypting a value

A handler gets the application's encrypter from `r.Encrypter()`, and encrypts a string with `EncryptString`. Say your `accounts` table has a nullable `github_token` column, and a settings page lets an account's owner paste in a GitHub token. This handler encrypts the token before storing it:

```go
package settings

import (
	"github.com/laravel/go-framework/web"

	"app/store"
)

func StoreGitHubToken(r *web.Request) *web.Response {
	encrypter, err := r.Encrypter()
	if err != nil {
		return web.Fail(err)
	}

	token, err := encrypter.EncryptString(r.String("token"))
	if err != nil {
		return web.Fail(err)
	}

	if err := store.SaveGitHubToken(r.Context(), r.PathValue("account"), token); err != nil {
		return web.Fail(err)
	}

	return web.Back().With("status", "Token saved.")
}
```

The encrypted value is text several times longer than the secret, so store it in a `text` column. `r.Encrypter()` fails only when the application has no valid `APP_KEY`, and its error tells whoever reads the log to run `key:generate`.

<a name="decrypting-a-value"></a>
### Decrypting a value

`DecryptString` returns the original string. It fails when the value isn't one the encrypter made, when someone has changed it, or when it was encrypted with a key that is no longer in `APP_KEY` or `APP_PREVIOUS_KEYS`:

```go
import "fmt"

func ShowRepositories(r *web.Request) *web.Response {
	account, err := store.FindAccount(r.Context(), r.PathValue("account"))
	if err != nil {
		return web.Fail(err)
	}

	encrypter, err := r.Encrypter()
	if err != nil {
		return web.Fail(err)
	}

	token, err := encrypter.DecryptString(account.GitHubToken)
	if err != nil {
		return web.Fail(fmt.Errorf("decrypting the GitHub token of account %d: %w", account.ID, err))
	}

	repositories, err := store.GitHubRepositories(r.Context(), token)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(repositories)
}
```

A value from your own database that doesn't decrypt is a server error, because either the data is damaged or a key is missing. Failing with the error reports it and answers with a `500`.

A value that a visitor sent is different, because anyone may send anything. When you decrypt one, treat a failure as bad input and answer with a client error:

```go
import "net/http"

email, err := encrypter.DecryptString(r.Query("invitation"))
if err != nil {
	return web.Abortf(http.StatusForbidden, "This invitation is not valid.")
}
```

For a link that a visitor follows, a [signed URL](urls.md#signed-urls) is usually the better tool. It proves the link came from you without hiding what the link says.

<a name="encrypting-other-types"></a>
### Encrypting other types

`Encrypt` takes any value that encodes to JSON, such as a struct, a map, or a slice, and `Decrypt` decodes the result into the value you point it at:

```go
type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

payload, err := encrypter.Encrypt(Credentials{Username: "taylor", Password: "secret"})
if err != nil {
	return web.Fail(err)
}

var credentials Credentials
if err := encrypter.Decrypt(payload, &credentials); err != nil {
	return web.Fail(err)
}
```

Decrypt each value with the method that matches the one that encrypted it. `Encrypt` encodes its value as JSON and `EncryptString` doesn't, so a string from `EncryptString` isn't valid input for `Decrypt`.

<a name="outside-a-handler"></a>
### Outside a handler

The encrypter is a dependency, like a database connection, so code below the handler, such as a function in your `store` package, takes it as an argument. The handler passes in the encrypter that `r.Encrypter()` returned.

Code that runs without a request, such as a [command](console.md) or a [queued job](queues.md), receives the application instead, and takes the same encrypter from `app.Encrypter()`:

```go
encrypter, err := app.Encrypter()
if err != nil {
	return err
}
```

<a name="testing"></a>
## Testing

An application built with [`laraveltest.New`](testing.md#configuring-your-tests) has a new random key, so tests encrypt and decrypt without a `.env` file. Test the behavior your visitors see: store a value through one route, then check that another route reads it back.

To check that a stored value is encrypted, or to prepare an encrypted value for a test, use the encrypter of the application under test, `client.App().Encrypter()`. This test saves a token through the `StoreGitHubToken` handler from [Encrypting a value](#encrypting-a-value), at a route such as `POST /accounts/{account}/github-token`, then decrypts what it stored:

```go
package routes_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
	"app/services"
	"app/store"
)

func TestTheGitHubTokenIsStoredEncrypted(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options(services.Services{}))
	client.Post("/accounts/1/github-token", url.Values{"token": {"ghp_secret"}}).AssertStatus(http.StatusFound)

	encrypter, err := client.App().Encrypter()
	if err != nil {
		t.Fatal(err)
	}

	account, err := store.FindAccount(t.Context(), "1")
	if err != nil {
		t.Fatal(err)
	}

	token, err := encrypter.DecryptString(account.GitHubToken)
	if err != nil || token != "ghp_secret" {
		t.Errorf("the stored token decrypts to %q, %v", token, err)
	}
}
```

For an [`Encrypted` column](#encrypting-model-columns), such as the `github_token` of a `user` that your test created, read the column with SQL of your own, which scans the ciphertext into a `string`, then decrypt it the same way:

```go
var stored string
if err := client.DB().SelectOne(t.Context(), &stored, "select github_token from users where id = ?", user.ID); err != nil {
	t.Fatal(err)
}

token, err := encrypter.DecryptString(stored)
```
