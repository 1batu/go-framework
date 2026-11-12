# File storage

- [Introduction](#introduction)
- [Configuration](#configuration)
    - [The public disk](#the-public-disk)
    - [S3-compatible disks](#s3-compatible-disks)
        - [AWS credentials](#aws-credentials)
    - [Read-through disks](#read-through-disks)
- [Obtaining disk instances](#obtaining-disk-instances)
    - [On-demand disks](#on-demand-disks)
- [Retrieving files](#retrieving-files)
    - [Downloading files](#downloading-files)
    - [File URLs](#file-urls)
    - [Temporary URLs](#temporary-urls)
    - [File metadata](#file-metadata)
- [Storing files](#storing-files)
    - [Streaming large files](#streaming-large-files)
    - [Copying and moving files](#copying-and-moving-files)
    - [File uploads](#file-uploads)
- [Deleting files](#deleting-files)
- [Directories](#directories)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Applications store all kinds of files: avatars that users upload, invoices you generate, exports for a nightly report. The `storage` package gives you one API for files on your server's disk and in S3-compatible object storage, so your code reads and writes a file the same way wherever it lives. Moving from local storage in development to S3 in production takes only a change to your `.env` file.

<a name="configuration"></a>
## Configuration

Files live on named disks. Each disk is a directory on your server or a bucket in S3-compatible storage. `FILESYSTEM_DISK` names the default disk, which `r.Storage()` returns. Laravel defines these disks for you:

| Disk | Keeps files | Who may download them |
| --- | --- | --- |
| `local` | In `storage/app/private`. This is the default disk | Your handlers, and anyone with a [temporary URL](#temporary-urls) |
| `public` | In `storage/app/public` | Anyone, from `/storage` |
| `s3` | In the bucket that the `AWS_*` variables configure. It's there once you set `AWS_BUCKET` | Whoever your bucket's policy allows |

`config.Filesystems.Disks` holds the disks, by name, and you may add disks of your own to it. Build the configuration in `bootstrap/app.go`. A local disk's root is relative to your application's [base path](configuration.md#the-base-path):

```go
// bootstrap/app.go
func Options() laravel.Options {
	cfg := config.FromEnv(config.ReadEnv(config.Root()))
	cfg.Filesystems.Disks["documents"] = config.LocalDisk{Root: "storage/app/documents"}

	return laravel.Options{
		Config: cfg,
		// ...
	}
}
```

The application checks the disks when it starts, and stops with a list of the problems it finds, such as two disks with the same mount or a `FILESYSTEM_DISK` that names no disk.

<a name="the-public-disk"></a>
### The public disk

The `public` disk is for files that anyone may download, such as avatars. Your application serves its files at `/storage`, so a file stored at `avatars/1.png` is at `https://example.com/storage/avatars/1.png`. You don't need to create a symbolic link.

A local disk that you add isn't served at all until you give it a `Mount`, the URL path that serves its files. With a mount alone, only [temporary URLs](#temporary-urls) can download its files. Set `Public` to let anyone download them:

```go
cfg.Filesystems.Disks["images"] = config.LocalDisk{Root: "storage/app/images", Mount: "/images", Public: true}

cfg.Filesystems.Disks["documents"] = config.LocalDisk{Root: "storage/app/documents", Mount: "/documents"}
```

A mount serves files only to requests that match none of your routes, so if one of your routes uses the same path as a file, the route wins. `route:list` shows each mount as a route named after its disk, such as `storage.public`.

<a name="s3-compatible-disks"></a>
### S3-compatible disks

To store files in Amazon S3, fill in the `AWS_*` variables in your `.env` file. Setting `AWS_BUCKET` adds the `s3` disk:

```ini
FILESYSTEM_DISK=s3

AWS_ACCESS_KEY_ID=your-key
AWS_SECRET_ACCESS_KEY=your-secret
AWS_DEFAULT_REGION=us-east-1
AWS_BUCKET=your-bucket
```

Laravel talks to S3 over its HTTP API and signs each request itself, so you don't need an AWS SDK. On a server that runs with an IAM role, such as an EC2 instance, an ECS task, or an EKS pod, leave out the keys: Laravel finds the role's credentials, as the [next section](#aws-credentials) describes.

The `s3` disk also works with other S3-compatible services, such as Cloudflare R2, DigitalOcean Spaces, and MinIO. Set `AWS_ENDPOINT` to the service's endpoint. MinIO and some other services also need `AWS_USE_PATH_STYLE_ENDPOINT`:

```ini
AWS_ENDPOINT=https://objects.example.com
AWS_USE_PATH_STYLE_ENDPOINT=true
AWS_URL=https://cdn.example.com
```

`AWS_URL` is the start of the disk's [public URLs](#file-urls), such as your CDN's URL. Your bucket's policy decides who may download its files. Laravel never changes a file's permissions, so a public URL to a file in a private bucket doesn't make the file downloadable.

For Cloudflare R2, create an API token with access to the bucket, and use your account's endpoint. R2 takes the region `auto`:

```ini
FILESYSTEM_DISK=s3

AWS_ACCESS_KEY_ID=your-r2-access-key-id
AWS_SECRET_ACCESS_KEY=your-r2-secret-access-key
AWS_DEFAULT_REGION=auto
AWS_BUCKET=your-bucket
AWS_ENDPOINT=https://<ACCOUNT_ID>.r2.cloudflarestorage.com
AWS_URL=https://pub-<HASH>.r2.dev
```

Set `AWS_URL` to the bucket's public URL, its `r2.dev` address or a custom domain you've connected, so `URL` returns links that browsers can open. [Temporary URLs](#temporary-urls) are signed for R2's API, so they point at the `AWS_ENDPOINT` host rather than `AWS_URL`, and they work on a private bucket. To let browsers upload to a `TemporaryUploadURL`, add a CORS rule to the bucket in Cloudflare's dashboard that allows `PUT` from your application's origin, with the `Content-Type` header.

To add another S3 disk, such as a second bucket, add a `config.S3Disk`:

```go
cfg.Filesystems.Disks["documents"] = config.S3Disk{
	Bucket: "acme-documents",
	Region: "eu-west-1",
	URL:    "https://documents.example.com",
	Credentials: config.AWSCredentials{
		AccessKeyID:     env.String("DOCUMENTS_ACCESS_KEY_ID", ""),
		SecretAccessKey: env.String("DOCUMENTS_SECRET_ACCESS_KEY", ""),
	},
}
```

<a name="aws-credentials"></a>
#### AWS credentials

Long-lived access keys in `.env` work, but on AWS you'll usually give the server an IAM role instead, so there's no secret to copy around or rotate. When a disk has no keys, Laravel looks for credentials where the AWS command line tool does, in this order:

1. `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` in the environment, with `AWS_SESSION_TOKEN` for temporary credentials.
2. The profile that `AWS_PROFILE` names in `~/.aws/config` and `~/.aws/credentials`, or the `default` profile. The profile may hold keys, assume a role with `role_arn`, use a login from `aws sso login`, or run a `credential_process`.
3. A web identity token from `AWS_WEB_IDENTITY_TOKEN_FILE` and `AWS_ROLE_ARN`, which EKS gives pods that use IAM roles for service accounts.
4. The ECS container credentials endpoint, which ECS tasks and EKS Pod Identity provide.
5. The EC2 instance metadata service, for the instance's IAM role.

On EC2, ECS, and EKS, the platform sets all of this up, so attaching the role is the only step. On your own machine, `AWS_PROFILE` lets you work as a profile you already use with the AWS command line tool:

```ini
AWS_PROFILE=acme-staging
AWS_BUCKET=acme-staging-uploads
```

To assume a role from another profile's keys, such as a deploy role in a second account, name the role and its source in `~/.aws/config`:

```ini
[profile acme-staging]
role_arn = arn:aws:iam::123456789012:role/uploads
source_profile = acme
region = eu-west-1
```

Laravel keeps the credentials it finds and fetches new ones a few minutes before they expire, so temporary credentials never interrupt requests. When it finds none, the disk's operations fail with an error that lists where it looked. A machine that never uses S3 needn't have credentials: the application still starts, and only the disk's operations fail.

A login from `aws sso login` lasts as long as your SSO administrator allows, eight hours by default. Laravel refreshes the login's short-lived token as the AWS command line tool does, and writes the new token back to `~/.aws/sso/cache`. When the session itself ends, the disk's operations fail with an error that tells you to run `aws sso login` again.

> [!NOTE]
> A profile that needs an MFA code can't sign a server's requests.

The region works the same way. `AWS_DEFAULT_REGION` sets it when you give it one. Otherwise, Laravel looks where the AWS command line tool does: `AWS_REGION`, then the `region` in the profile, then the EC2 instance metadata service, for the instance's own region. Without any of them, the region is `us-east-1`. A disk with an `AWS_ENDPOINT`, such as R2 or MinIO, isn't on AWS, so Laravel skips the metadata service for it and uses `us-east-1` straight away. Laravel looks the region up the first time the disk needs it, so an application that never touches S3 doesn't wait for the metadata service. If the metadata service fails to answer, Laravel uses `us-east-1` for that request and asks again a minute later.

<a name="read-through-disks"></a>
### Read-through disks

When you move your files from one disk to another, such as from local storage to S3, a read-through disk lets your application keep running while the files move. It reads each file from its primary disk, or from its fallback when the primary doesn't have the file. It writes to the primary:

```go
cfg.Filesystems.Disks["uploads"] = config.ReadThroughDisk{Primary: "s3", Fallback: "local"}
```

When a read finds a file on the fallback, the disk copies the file to the primary, so the next read finds it there. If that copy fails, Laravel logs the failure and the read still returns the file. To fail the read instead, set `Promotion` to `config.PromoteRequired`. To leave files on the fallback, set it to `config.PromoteNever`.

Deleting a file deletes it from both disks, so an old copy can't come back from the fallback. Listing a directory lists the primary's files.

<a name="obtaining-disk-instances"></a>
## Obtaining disk instances

`r.Storage()` returns the default disk. This handler writes a report to it:

```go
package reports

import (
	"github.com/laravel/go-framework/web"
)

func Store(r *web.Request) *web.Response {
	err := r.Storage().Put(r.Context(), "reports/monthly.csv", []byte("name,total\nTaylor,42\n"))
	if err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

To use another disk, pass its name to `Disk`. The disk it returns has the same methods:

```go
err := r.Storage().Disk("s3").Put(r.Context(), "reports/monthly.csv", report)
```

`Disk` panics when no disk has the name, since disk names are part of your program. Outside a request, such as in a [command](console.md), `app.Storage()` returns the same disks.

Paths are relative to the disk's root and use slashes, so on the `local` disk, `reports/monthly.csv` is `storage/app/private/reports/monthly.csv`. A path that starts with `/` or has a `..` segment fails with an error that matches `fs.ErrInvalid`.

<a name="on-demand-disks"></a>
### On-demand disks

Sometimes you need a disk that your configuration doesn't define, such as a directory that a console command receives as an argument. Pass its configuration to `Build`:

```go
imports, err := app.Storage().Build(config.LocalDisk{Root: "/var/imports"})
if err != nil {
	return err
}

orders, err := imports.Get(ctx, "orders.csv")
```

A built disk isn't served, so it has no mount and no URLs. It can still send [downloads](#downloading-files).

<a name="retrieving-files"></a>
## Retrieving files

`Get` reads a file's contents, and `JSON` decodes a JSON file into a value:

```go
contents, err := r.Storage().Get(r.Context(), "reports/monthly.csv")

var settings Settings
err = r.Storage().JSON(r.Context(), "settings.json", &settings)
```

`Get` and `JSON` read the whole file into memory, so they refuse a file over 8 MiB with an error that matches `storage.ErrTooLarge`. To read a larger file, raise the limit with `GetWithLimit`, or [stream](#streaming-large-files) the file.

`Exists` and `Missing` tell you whether a file is there:

```go
exists, err := r.Storage().Exists(r.Context(), "reports/monthly.csv")
```

Reading a missing file fails with an error that matches `fs.ErrNotExist`. When a handler returns that error, the visitor sees a server error, because a file your application expects is usually one it stored itself. When the request names the file, answer with a `404` instead:

```go
package reports

import (
	"errors"
	"io/fs"
	"net/http"

	"github.com/laravel/go-framework/web"
)

func Show(r *web.Request) *web.Response {
	contents, err := r.Storage().Get(r.Context(), "reports/"+r.PathValue("name"))
	if errors.Is(err, fs.ErrNotExist) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(string(contents))
}
```

A disk is also an `fs.FS`, so it works with `fs.ReadFile` and anything else that reads from one, such as a mail attachment. Its reads have no deadline, so in a handler, prefer the methods above, which take the request's context.

<a name="downloading-files"></a>
### Downloading files

To send a file to the user, return `web.DiskDownload` from a handler. The browser saves the file under the name you give it, or under the last segment of its path when the name is `""`. To show the file in the browser instead, such as a PDF or an image, return `web.DiskFile`. Both answer with a `404` when the file is missing:

```go
package invoices

import (
	"fmt"

	"github.com/laravel/go-framework/web"
)

func Download(r *web.Request) *web.Response {
	// Check that the user may see the invoice...

	return web.DiskDownload(r.Storage(), fmt.Sprintf("invoices/%s.pdf", r.PathValue("invoice")), "Invoice.pdf")
}
```

Because every download goes through your handler, you may check the user's permission each time. Use a download for private files, such as invoices, rather than a URL that anyone could share. Both responses answer range requests, so a browser can resume a large download or seek in a video.

<a name="file-urls"></a>
### File URLs

`URL` returns a file's public URL. It works for the `public` disk, other local disks with `Public`, and S3 disks:

```go
link, err := r.Storage().Disk("public").URL(r.Context(), "avatars/1.png")
```

On the `public` disk, this URL is `https://example.com/storage/avatars/1.png`, on the host the request arrived at. On an S3 disk, the URL starts with `AWS_URL` when you set it, and with the bucket's own URL otherwise. A disk without public URLs fails with an error that matches `errors.ErrUnsupported`.

<a name="temporary-urls"></a>
### Temporary URLs

To share a private file for a short time, create a temporary URL. Anyone with the URL may download the file until it expires, so check the user's permission before you give one out:

```go
link, err := r.Storage().TemporaryURL(r.Context(), "invoices/1.pdf", 5*time.Minute)
```

On a local disk, Laravel signs the URL with your application key and serves the file from the disk's mount, so a local disk needs a [mount](#the-public-disk) for temporary URLs. On S3, the URL takes the browser straight to your bucket, for up to a week.

A browser may also upload a file straight to a disk. On S3, this keeps large files, such as videos, from passing through your application. `TemporaryUploadURL` returns the URL, along with the method and headers that the browser must send unchanged:

```go
upload, err := r.Storage().TemporaryUploadURL(r.Context(), "incoming/video.mp4", 5*time.Minute)
if err != nil {
	return web.Fail(err)
}

return web.JSON(map[string]any{"url": upload.URL, "method": upload.Method, "headers": upload.Header})
```

On a local disk, the upload counts against the [uploads limit](routing.md#request-limits), 16 MiB by default.

<a name="file-metadata"></a>
### File metadata

`Size`, `LastModified`, and `MimeType` return a file's details, and `Metadata` returns all three at once:

```go
size, err := r.Storage().Size(r.Context(), "reports/monthly.csv")

modified, err := r.Storage().LastModified(r.Context(), "reports/monthly.csv")
```

The MIME type comes from the file's name or from the storage service, not from the file's contents, so don't trust it to tell you what the file holds.

<a name="storing-files"></a>
## Storing files

`Put` writes a file, and replaces any file already at the path:

```go
err := r.Storage().Put(r.Context(), "reports/monthly.csv", []byte("name,total\nTaylor,42\n"))
```

On a local disk, a file only appears once it's complete, so a request that reads it while it's being written never sees half a file. Only your application's user may read the files on a private local disk.

<a name="streaming-large-files"></a>
### Streaming large files

`Put` holds the whole file in memory. For a large file, such as a video or a database export, use `WriteStream`, which writes what an `io.Reader` reads as it arrives. This command saves a large export from a partner's API to S3:

```go
package commands

import (
	"context"
	"fmt"
	"net/http"

	laravel "github.com/laravel/go-framework"
)

func importOrders(ctx context.Context, app *laravel.App) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://partner.example.com/exports/orders.csv", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the partner answered %s", res.Status)
	}

	return app.Storage().Disk("s3").WriteStream(ctx, "exports/orders.csv", res.Body)
}
```

On S3, a stream over 8 MiB goes up in 8 MiB parts, so the file never has to fit in memory.

`ReadStream` opens a file for reading, whatever its size. The `*storage.File` it returns is an `io.ReadSeekCloser` with the file's `Size`, `ContentType`, and `LastModified`. Close it when you're done. You may pass it to `WriteStream` on another disk, or to `io.Copy`.

<a name="copying-and-moving-files"></a>
### Copying and moving files

`Copy` and `Move` copy or move a file within a disk. `CopyToDisk` and `MoveToDisk` copy or move a file to another disk, at the path you give, or at the same path when you give `""`:

```go
err := r.Storage().Copy(ctx, "reports/annual.pdf", "archive/annual.pdf")

local := r.Storage().Disk("local")
s3 := r.Storage().Disk("s3")

err = local.CopyToDisk(ctx, "reports/annual.pdf", s3, "")
err = local.MoveToDisk(ctx, "reports/annual.pdf", s3, "archive/annual.pdf")
```

Moving a file to another disk copies it, then deletes the original. If the copy fails, the original stays where it was. Between two disks in the same S3 region, the copy happens inside S3, without the file passing through your application.

<a name="file-uploads"></a>
### File uploads

Most files that your users send you, such as avatars and documents, arrive as uploads. Declare the upload as a `*web.Upload` field of a [validated struct](validation.md#files), then call `Store` with a disk and a directory. `Store` saves the file in that directory under a random name, with an extension that matches its contents. It returns the file's path on the disk, for you to keep in your database:

```go
package avatars

import (
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
)

type UpdateAvatar struct {
	Avatar *web.Upload `json:"avatar"`
}

func (UpdateAvatar) Rules() validation.Rules {
	return validation.Rules{
		"avatar": {rule.Required, rule.Image, rule.Max(2048)},
	}
}

func Update(r *web.Request) *web.Response {
	var form UpdateAvatar
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	path, err := form.Avatar.Store(r.Context(), r.Storage().Disk("public"), "avatars")
	if err != nil {
		return web.Fail(err)
	}

	// Save the path on the user...

	return web.Back()
}
```

Pass `r.Storage()` to store the file on the default disk. To choose the file's name, use `StoreAs`. This handler, for a route such as `POST /users/{user}/avatar`, names each user's avatar after their ID:

```go
func UpdateFor(r *web.Request) *web.Response {
	// Check that the visitor may change this user's avatar...

	id, err := r.PathInt("user")
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	var form UpdateAvatar
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	name := fmt.Sprintf("%d.%s", id, form.Avatar.Extension())
	if _, err := form.Avatar.StoreAs(r.Context(), r.Storage().Disk("public"), "avatars", name); err != nil {
		return web.Fail(err)
	}

	return web.Back()
}
```

`Extension` comes from the file's bytes, not from the name the user gave it, so a user can't choose it. Once the `Image` rule passes, it's always an image type, such as `png` or `jpg`.

Never pass the upload's `Name` to `StoreAs`. The user chooses that name, so one user could name their upload after another user's avatar and replace it. [Requests](requests.md#files) describes the other details of an upload.

<a name="deleting-files"></a>
## Deleting files

`Delete` removes a file. Deleting a file that isn't there succeeds:

```go
err := r.Storage().Delete(r.Context(), "avatars/1.png")
```

<a name="directories"></a>
## Directories

`Files` lists the files in a directory, and `AllFiles` also lists the files in its subdirectories. `Directories` and `AllDirectories` list directories the same way. Each returns an iterator of paths and errors, which you range over:

```go
for path, err := range r.Storage().Files(r.Context(), "reports") {
	if err != nil {
		return web.Fail(err)
	}
	// ...
}
```

`MakeDirectory` creates a directory, `DirectoryExists` tells you whether one is there, and `DeleteDirectory` deletes a directory with everything in it.

<a name="testing"></a>
## Testing

`laraveltest.FakeDisk` replaces disks with empty temporary directories for the test, even disks that use S3, so a test never touches your real files. `client.Disk` returns a disk with assertions about its files. This test uploads an avatar to the `UpdateFor` handler from [File uploads](#file-uploads):

```go
package routes_test

import (
	"os"
	"testing"

	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/webtest"

	"app/bootstrap"
)

func TestUsersCanUploadAnAvatar(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options(), laraveltest.FakeDisk("public"))

	avatar, err := os.ReadFile("testdata/avatar.png")
	if err != nil {
		t.Fatal(err)
	}

	client.Upload("/users/1/avatar", nil, webtest.File{Field: "avatar", Name: "avatar.png", Content: avatar})

	client.Disk("public").AssertExists("avatars/1.png")
}
```

`AssertMissing` checks that a file isn't there, and `AssertContents` checks a file's contents. A faked disk keeps its mount, so its URLs still work, and a faked S3 disk serves its files at `/<name>`. Each test's fake is a directory of its own, so tests that run at the same time never share files. [Testing](testing.md) describes how to send other kinds of request.
