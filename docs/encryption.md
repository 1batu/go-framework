# Encryption

- [Introduction](#introduction)
- [Configuration](#configuration)
    - [Rotating your encryption key](#rotating-your-encryption-key)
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

Values you stored in your database stay encrypted with the old key until you encrypt them again, so keep a previous key for as long as you have data encrypted with it.

<a name="using-the-encrypter"></a>
## Using the encrypter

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

The encrypted value is text, and it is several times longer than the secret, so store it in a `text` column.

`r.Encrypter()` returns an error only when the application has no valid `APP_KEY`. Pass it to `web.Fail`, and the error's message tells whoever reads the log to run `key:generate`.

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

	// Call GitHub with the token...
}
```

A value from your own database that doesn't decrypt is a server error: either the data is damaged or a key is missing. Failing with the error reports it and answers with a `500`, which is what you want.

A value that a visitor sent is different, because anyone may send anything. When you decrypt one, treat a failure as bad input and answer with a client error:

```go
import "net/http"

email, err := encrypter.DecryptString(r.Query("invitation"))
if err != nil {
	return web.Abortf(http.StatusForbidden, "This invitation is not valid.")
}
```

To tell the failures apart, match the error with `errors.Is` against `crypt.ErrInvalidPayload`, `crypt.ErrInvalidMAC`, or `crypt.ErrDecrypt`.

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

The encrypter is a dependency of your application, like a database connection. Code below the handler, such as a function in your `store` package, receives it as an argument and doesn't look for it anywhere:

```go
package store

import "github.com/laravel/go-framework/crypt"

func GitHubToken(encrypter *crypt.Encrypter, account *Account) (string, error) {
	return encrypter.DecryptString(account.GitHubToken)
}
```

The handler passes in the encrypter that `r.Encrypter()` returned. Code that runs without a request, such as a command, builds the same encrypter from the application's [configuration](configuration.md) with `crypt.New`:

```go
keys := app.Config().App
encrypter, err := crypt.New(keys.Key, keys.Cipher, keys.PreviousKeys...)
```

To encrypt with a key other than the application's, make an encrypter of your own with `crypt.New`, which takes a key in the form `key:generate` writes, a cipher, and any previous keys:

```go
encrypter, err := crypt.New(exportKey, crypt.AES256GCM)
```

<a name="testing"></a>
## Testing

An application built with [`laraveltest.New`](testing.md#writing-tests) has a new random key, so tests encrypt and decrypt without a `.env` file. Test the behavior your visitors see: store a value through one route, then check that another route reads it back.

To check that a stored value is encrypted, or to prepare an encrypted value for a test, build an encrypter with the key of the application under test:

```go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
)

func TestTheGitHubTokenIsStoredEncrypted(t *testing.T) {
	options := bootstrap.Options()
	options.Config = laraveltest.Config()

	client := laraveltest.New(t, options)

	encrypter, err := crypt.New(options.Config.App.Key, options.Config.App.Cipher)
	if err != nil {
		t.Fatal(err)
	}

	// Send requests with client, then decrypt what they stored with encrypter...
}
```
