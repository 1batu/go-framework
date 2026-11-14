# Validation

- [Introduction](#introduction)
- [Validation quickstart](#validation-quickstart)
    - [Defining the input](#defining-the-input)
    - [Optional fields](#optional-fields)
    - [Fields a request may leave out](#fields-a-request-may-leave-out)
    - [Stopping on a field's first failure](#bail)
    - [Validation responses](#validation-responses)
- [Displaying errors and old input](#errors-and-old-input)
    - [Pages with several forms](#pages-with-several-forms)
- [Rules from the request](#rules-from-the-request)
    - [Authorizing the request](#authorizing-the-request)
    - [Adding errors after validation](#adding-errors-after-validation)
    - [Responding to invalid input yourself](#responding-to-invalid-input-yourself)
- [Filters that ignore bad values](#lenient-input)
- [Available rules](#rules)
    - [Presence and acceptance](#presence-and-acceptance)
    - [Text and choices](#text-and-choices)
    - [Sizes and numbers](#sizes-and-numbers)
    - [Dates and times](#dates-and-times)
    - [Formats](#formats)
    - [Files](#files)
    - [Database records](#database-records)
    - [Current password](#current-password)
- [Conditional rules](#conditional-rules)
- [Nested objects and lists](#nested-objects-and-lists)
- [Custom messages and labels](#custom-messages-and-labels)
- [Custom rules](#custom-rules)
    - [Validating data without a request](#validating-data-without-a-request)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Every form and API endpoint receives input you can't trust. A sign-up form may arrive without an email address, and an API client may order `-3` of a product. Laravel lets you describe the input you expect as a Go struct, give it rules, and fill it from the request in one call. When the input fails, Laravel sends the response that fits the request, such as a redirect back to the form with the errors, so the rest of your handler sees only input that passed.

Laravel includes rules for text, numbers, dates, formats such as email addresses, and uploaded files, and you may write your own. Let's start with a complete example.

<a name="validation-quickstart"></a>
## Validation quickstart

Say your application lets users write blog posts. Your `routes/web.go` file has a route that shows the form and one that stores the post:

```go
package routes

import (
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/routing"

	"app/handlers/posts"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/posts/create", posts.Create).Name("posts.create")
	route.Post("/posts", posts.Store).Name("posts.store")
}
```

<a name="defining-the-input"></a>
### Defining the input

In the handler's package, describe the form's input as a struct with `json` tags, as you would for [`r.Bind`](requests.md#binding-input-to-a-struct). Give the struct a `Rules` method that returns each field's rules, keyed by the field's `json` name. Then call `r.Validate` in the handler:

```go
package posts

import (
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/store"
)

type StorePost struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Status string `json:"status"`
}

func (StorePost) Rules() validation.Rules {
	return validation.Rules{
		"title":  {rule.Required, rule.Max(255)},
		"body":   {rule.Required, rule.Min(10)},
		"status": {rule.Required, rule.In("draft", "published")},
	}
}

func Store(r *web.Request) *web.Response {
	var form StorePost
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	post, err := store.CreatePost(r, form.Title, form.Body, form.Status)
	if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("posts.show", "post", post.ID)
}
```

`Validate` fills the struct and checks the input against the rules. When the input fails, it returns an error that you pass to `web.Fail` as it is, and Laravel answers as [Validation responses](#validation-responses) describes. Rules run in the order you write them, and [Available rules](#rules) lists every rule.

The field's Go type is a rule too, so you don't need rules for it. A string field accepts only text, and an `int` field accepts only whole numbers: `age=abc` fails with "The age field must be an integer.", and the field's other rules don't run. To change that message, give the form a [custom message](#custom-messages-and-labels) for `age.integer`.

A rule key that names no field of the struct, such as a misspelled `"tilte"`, panics the first time the form is validated, so your tests catch it before a visitor does.

<a name="optional-fields"></a>
### Optional fields

Rules other than the [presence rules](#presence-and-acceptance) skip a field that's missing, `null`, or blank. So a field without `rule.Required` is optional, and its other rules check it only when the request sends a value:

```go
type StorePost struct {
	Title   string  `json:"title"`
	Excerpt *string `json:"excerpt"`
}

func (StorePost) Rules() validation.Rules {
	return validation.Rules{
		"title":   {rule.Required, rule.Max(255)},
		"excerpt": {rule.Max(500)},
	}
}
```

Laravel's `ConvertEmptyStrings` [middleware](middleware.md) turns an empty text input into `null` before validation runs. Declare an optional field as a pointer, as `Excerpt` is, when your handler needs to tell "left empty" from an empty string. The pointer is `nil` when the field was empty.

<a name="fields-a-request-may-leave-out"></a>
### Fields a request may leave out

A pointer can't tell a field the request left out from one it sent empty. An HTML form sends every field, so that's usually fine. A JSON `PATCH` request, or an Inertia form that sends only what changed, leaves out the fields the user didn't touch. There, a missing field means "keep the current value", and `null` means "clear it".

Declare those fields as `validation.Sometimes[T]`. When the request leaves a field out, its `Present` is `false`, and validation skips all of its rules, `rule.Required` included. When the request sends it, `Present` is `true`, `Value` holds what it sent, and its rules run as usual:

```go
package profile

import (
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
)

type EditProfile struct {
	Name validation.Sometimes[string]  `json:"name"`
	Bio  validation.Sometimes[*string] `json:"bio"`
}

func (EditProfile) Rules() validation.Rules {
	return validation.Rules{
		"name": {rule.Required, rule.Max(255)},
		"bio":  {rule.Max(1000)},
	}
}

func Update(r *web.Request) *web.Response {
	var form EditProfile
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	changes := map[string]any{}
	if name, ok := form.Name.Get(); ok {
		changes["name"] = name
	}
	if bio, ok := form.Bio.Get(); ok {
		changes["bio"] = bio
	}

	// Save the changes...

	return web.Back()
}
```

| The request | `Name` | `Bio` |
| --- | --- | --- |
| Leaves out both fields | Not present | Not present |
| Sends `name` as `"Taylor"` | Present, `"Taylor"` | Not present |
| Sends `bio` as `null` or blank | Not present | Present, `nil` |
| Sends `name` as `null` or blank | Fails: "The name field is required." | Not present |

So `rule.Required` on a `Sometimes` field means "not empty, if sent". A `Sometimes` struct skips the rules of the fields inside it too, so `"address.city": {rule.Required}` applies only when the request sends an `address`.

<a name="bail"></a>
### Stopping on a field's first failure

A field reports every rule it fails, so a too-short title with a digit in it gets two messages. To stop checking a field after its first failure, put `rule.Bail` in its rules:

```go
"username": {rule.Bail, rule.Required, rule.Min(3), rule.AlphaDash},
```

`Bail` stops only its own field, so the user still sees every field that needs fixing. When `rule.Required` or another presence rule fails, Laravel skips the rest of that field's rules even without `Bail`.

<a name="validation-responses"></a>
### Validation responses

When validation fails, Laravel answers based on the request:

- A browser form on a route in the `web` group gets a redirect back to the previous page. The errors and the submitted input go in the session, so the form can [show them](#errors-and-old-input). Password fields and uploaded files are never kept.
- An [Inertia](inertia.md#validation-errors) form gets the same redirect, and the page receives the errors in its `errors` prop.
- A request that [expects JSON](requests.md#content-negotiation), or a route in the `api` group, gets a `422 Unprocessable Content` with the errors as JSON.
- A browser request to a route without a session can't carry errors through a redirect, so it gets the `422` error page.

The JSON response has a `message` with the first error and a count of the rest, and an `errors` object with each field's messages. Nested fields use dots in their keys:

```json
{
    "message": "The title field is required. (and 1 more error)",
    "errors": {
        "title": ["The title field is required."],
        "author.name": ["The author.name field is required."]
    }
}
```

<a name="errors-and-old-input"></a>
## Displaying errors and old input

After a failed form redirects back, the next request has the errors and the user's input in the session. In a [view](views.md), `view.Old` returns a field's submitted value, with an optional default, and `view.Error` returns its first error:

```templ
// resources/views/posts.templ

templ PostsCreate() {
	<form method="POST" action={ urls.Route(ctx, "posts.store") }>
		@view.CSRFField()

		<label for="title">Title</label>
		<input id="title" name="title" value={ view.Old(ctx, "title") }/>

		if message := view.Error(ctx, "title"); message != "" {
			<p class="error">{ message }</p>
		}

		<button>Publish</button>
	</form>
}
```

The handler that shows the form passes no errors or input of its own:

```go
func Create(r *web.Request) *web.Response {
	return web.View(views.PostsCreate())
}
```

Both are flash data, so they're gone after the request that shows the form. `view.Errors` returns every field's messages, for a list above the form, as [Templates](templates.md#validation-errors-and-old-input) shows. Outside a view, `r.Session().Errors("")` and `r.Session().OldInput("title")` read the same values.

<a name="pages-with-several-forms"></a>
### Pages with several forms

When a page has two forms with the same field names, such as a login form and a sign-up form that both have `email`, give each form's errors a bag of their own. Validate with `r.ValidateIn` and the bag's name, and show the errors with the same name:

```go
var form Login
if err := r.ValidateIn("login", &form); err != nil {
	return web.Fail(err)
}
```

```templ
if message := view.Error(ctx, "email", "login"); message != "" {
	<p class="error">{ message }</p>
}
```

`r.Validate` uses the default bag, which `view.Error` and `view.Errors` read when you name no bag.

<a name="rules-from-the-request"></a>
## Rules from the request

Some rules depend on more than the field they check, such as a choice that only some users may pick, or a field whose format depends on another field. Give the form a `Rules` method that takes the request. `Validate` calls it once the input is bound, so the method can read the form's fields, the logged-in user, [feature flags](feature-flags.md), and anything else the request reaches. When it can't build the rules, such as when a feature check fails, it returns the error, and `Validate` returns that error.

Here, a monitor checks a URL or a host name depending on its kind, and only users with the `PingMonitors` feature may create ping monitors:

```go
package monitors

import (
	"github.com/laravel/go-framework/feature"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/features"
	"app/models"
)

type StoreMonitor struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
}

func (form StoreMonitor) Rules(r *web.Request) (validation.Rules, error) {
	user := r.User[models.User]()
	pings, err := feature.For(user).Active(r, features.PingMonitors)
	if err != nil {
		return nil, err
	}

	kinds := []string{"http"}
	if pings {
		kinds = append(kinds, "ping")
	}

	target := rule.Regex(`^[A-Za-z0-9.-]+$`)
	if form.Kind == "http" {
		target = rule.URL
	}

	return validation.Rules{
		"kind":   {rule.Required, rule.In(kinds...)},
		"target": {rule.Required, target},
	}, nil
}

func Store(r *web.Request) *web.Response {
	var form StoreMonitor
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	// Create the monitor...

	return web.Back()
}
```

A form has one `Rules` method, with the request or without it.

When a rule needs a value the handler already has, such as a team it loaded from the URL, give the form an unexported field for it, and set the field before you call `Validate`. Binding the input leaves unexported fields alone, so `Rules` can read it:

```go
package teams

import (
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type UpdateTeam struct {
	Name string `json:"name"`
	team models.Team
}

func (form UpdateTeam) Rules() validation.Rules {
	limit := 50
	if form.team.Premium {
		limit = 255
	}

	return validation.Rules{
		"name": {rule.Required, rule.Max(limit)},
	}
}

func Update(r *web.Request) *web.Response {
	team, err := model.FromRoute[models.Team](r, "team")
	if err != nil {
		return web.Fail(err)
	}

	form := UpdateTeam{team: team}
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	// Rename the team...

	return web.Back()
}
```

An `if` in `Rules` is a conditional rule, so the same approach covers any rule that only applies sometimes. It also covers a rule that needs a value from the request, such as the row that [`Unique`](#ignoring-a-row) should ignore.

<a name="authorizing-the-request"></a>
### Authorizing the request

An update form should check that the user may change the record before it checks the input, so a stranger who submits it sees a `403` rather than validation errors. Give the form type an `Authorize` method, and `Validate` calls it first. When it returns an error, `Validate` returns that error without validating the input, so the user gets its response rather than validation errors:

```go
package teams

import (
	"github.com/laravel/go-framework/auth"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type RenameTeam struct {
	Name string `json:"name"`
}

func (RenameTeam) Authorize(r *web.Request) error {
	team, err := model.FromRoute[models.Team](r, "team")
	if err != nil {
		return err
	}

	user := r.User[models.User]()
	if user == nil || user.ID != team.OwnerID {
		return auth.Deny("Only the team's owner can rename it.")
	}

	return nil
}

func (RenameTeam) Rules() validation.Rules {
	return validation.Rules{"name": {rule.Required, rule.Max(255)}}
}
```

Two answers are common enough to have their own functions. `auth.Authenticated(r)` lets any logged-in user submit the form, and sends a guest to the login page, or gives a `401` to a request that expects JSON. `auth.Authorize(r, ability)` checks one of your [abilities](authorization.md#authorizing-a-form).

<a name="adding-errors-after-validation"></a>
### Adding errors after validation

Some checks need more than the rules can express, such as a booking that can't start in the past. To reject the input from your handler, return `web.Invalid` with the field and its message. The user gets the same response as from a failed rule: a redirect back with the errors and old input, or a `422` for a JSON client:

```go
package bookings

import (
	"time"

	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
)

type StoreBooking struct {
	StartsOn string `json:"starts_on"`
}

func (StoreBooking) Rules() validation.Rules {
	return validation.Rules{
		"starts_on": {rule.Required, rule.DateFormat(time.DateOnly)},
	}
}

func Store(r *web.Request) *web.Response {
	var form StoreBooking
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	startsOn, _ := time.Parse(time.DateOnly, form.StartsOn)
	if startsOn.Before(time.Now().Truncate(24 * time.Hour)) {
		return web.Invalid("starts_on", "The arrival date can't be in the past.")
	}

	// Store the booking...

	return web.RedirectRoute("bookings.index")
}
```

Name a nested field by its path, such as `items.0.quantity`. To report several fields at once, or to use a form's bag on a page with [several forms](#pages-with-several-forms), fail with a `web.InputError` of your own:

```go
return web.Fail(&web.InputError{
	Bag: "booking",
	Fields: validation.Errors{
		{Field: "starts_on", Messages: []string{"The arrival date can't be in the past."}},
		{Field: "guests", Messages: []string{"Only 4 guests fit in this room."}},
	},
})
```

<a name="responding-to-invalid-input-yourself"></a>
### Responding to invalid input yourself

`web.Fail` covers most handlers. To decide what happens when validation fails, look for a `*web.InputError` with `errors.AsType`. This handler validates an `ApplyCoupon` form and sends the shopper to the cart, rather than back, with the errors and the input:

```go
var form ApplyCoupon
err := r.Validate(&form)

if invalid, ok := errors.AsType[*web.InputError](err); ok {
	r.Session().FlashErrors(invalid.Bag, invalid.Fields)

	return web.Redirect("/cart").WithInput(r.All())
}
if err != nil {
	return web.Fail(err)
}
```

Any other error stopped validation before it could decide, such as a database outage in a [`Unique` rule](#database-records). Pass it to `web.Fail` so that it's reported.

<a name="lenient-input"></a>
## Filters that ignore bad values

A list page often reads its filters from the query string, as in `/issues?priority=high&assignee=7`. Users bookmark and share those URLs, so a filter may arrive with a value that's no longer valid. Redirecting back doesn't help a user who opened a bookmark, because there's no previous page with a form to show the error on. It's better to drop the bad filter and show the list.

To do that, call `r.ValidateLenient` instead of `r.Validate`. It leaves each field that fails its rules or doesn't fit its type at its zero value, such as an unknown priority or `assignee=abc` for an `int64`, and binds the rest:

```go
package issues

import (
	"github.com/laravel/go-framework/inertia"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
)

type IssueFilters struct {
	Priority string                       `json:"priority"`
	Assignee int64                        `json:"assignee"`
	Search   validation.Sometimes[string] `json:"q,omitzero"`
	Labels   []int64                      `json:"labels"`
}

func (IssueFilters) Rules() validation.Rules {
	return validation.Rules{
		"priority": {rule.In("low", "high")},
		"q":        {rule.Max(100)},
	}
}

func Index(r *web.Request) *web.Response {
	var filters IssueFilters
	if err := r.ValidateLenient(&filters); err != nil {
		return web.Fail(err)
	}

	// Query the issues that match the filters...

	return inertia.Render("Issues/Index", inertia.Props{"filters": filters})
}
```

`/issues?priority=bogus&assignee=7` reaches the rest of the handler with `Priority` empty and `Assignee` set to `7`. A field fails as a whole, so `labels[]=1&labels[]=urgent` leaves `Labels` empty. `ValidateLenient` returns an error only when validation couldn't run, such as a [`Unique` rule](#database-records) whose query failed.

<a name="rules"></a>
## Available rules

The rules are in the `github.com/laravel/go-framework/validation/rule` package. A rule with settings is a function, such as `rule.Max(255)`, and one without is a value, such as `rule.Required`.

<a name="presence-and-acceptance"></a>
### Presence and acceptance

These rules check whether a field is there, so they run even when it's missing or empty:

| Rule | Passes |
| --- | --- |
| `Required` | Present and not empty. `0` and `false` pass |
| `Filled` | Not empty, if it's present |
| `Present` | Present, even if empty |
| `Missing` | Absent. Even a `null` fails |
| `Prohibited` | Absent or empty |
| `Accepted` | `"yes"`, `"on"`, `"1"`, `1`, `true`, or `"true"`, as a checked box sends |
| `Declined` | `"no"`, `"off"`, `"0"`, `0`, `false`, or `"false"` |

<a name="text-and-choices"></a>
### Text and choices

| Rule | Passes |
| --- | --- |
| `In("draft", "published")` | One of the choices. A list passes when every item is one |
| `NotIn("admin", "root")` | None of the choices |
| `Confirmed` | The same as the `<name>_confirmation` field, such as `password_confirmation` |
| `Same("email")` | The same as another field |
| `Different("username")` | Different from another field |
| `Alpha` | Letters only |
| `AlphaNum` | Letters and numbers |
| `AlphaDash` | Letters, numbers, dashes, and underscores |
| `ASCII` | ASCII characters only |
| `Lowercase`, `Uppercase` | Text that is already lowercase, or uppercase |
| `StartsWith("+1", "+44")`, `EndsWith(".jpg")` | Starts or ends with one of the values |
| `DoesntStartWith("_")`, `DoesntEndWith(".exe")` | Starts or ends with none of the values |
| `Digits(4)`, `DigitsBetween(4, 6)` | Exactly 4 digits, or 4 to 6 |
| `MinDigits(4)`, `MaxDigits(6)` | At least 4 digits, or at most 6 |
| `String` | Text, for a field of type `any` |

`In` and `NotIn` also take the constants of an enum type, such as `rule.In(StatusDraft, StatusPublished)`. They compare each constant as a request would send it, so an `int` enum without a `MarshalText` method passes `0` and `1`. To pass a list of choices, spread a `[]string` into `In`.

<a name="sizes-and-numbers"></a>
### Sizes and numbers

Size rules measure a field by its Go type: characters for a `string`, the value for a number, items for a slice or map, and kilobytes for an upload. So `rule.Max(255)` on a title allows 255 characters, and on an `int` it allows up to 255:

| Rule | Passes |
| --- | --- |
| `Min(1)`, `Max(100)` | A size of at least 1, or at most 100 |
| `Between(1, 99)` | A size from 1 to 99, inclusive |
| `Size(2)` | A size of exactly 2 |
| `GT("minimum")`, `GTE("minimum")` | Greater than another field, or greater than or equal |
| `LT("price")`, `LTE("price")` | Less than another field, or less than or equal |
| `Decimal(2, 2)` | A number with exactly 2 decimal places. `Decimal(2, 4)` allows 2 to 4 |
| `MultipleOf(5)` | A multiple of 5 |
| `Numeric`, `Integer`, `Boolean` | A number, a whole number, or a boolean, for a field of type `any` or `string` |
| `List` | A list whose keys run 0, 1, 2, and so on |
| `Distinct` | A list item that no other item repeats, as in `"tags.*": {rule.Distinct}` |
| `Contains("editor")` | A list that includes every one of the values |
| `DoesntContain("admin")` | A list that includes none of the values |
| `AllowedKeys("theme", "locale")` | A map or object whose keys are all among these |
| `RequiredKeys("theme")` | A map or object that has every one of these keys |

For a map of settings, `AllowedKeys` rejects keys you don't expect, and `RequiredKeys` requires some keys to exist:

```go
type UpdatePreferences struct {
	Preferences map[string]string `json:"preferences"`
}

func (UpdatePreferences) Rules() validation.Rules {
	return validation.Rules{
		"preferences": {rule.Required, rule.AllowedKeys("theme", "locale"), rule.RequiredKeys("theme")},
	}
}
```

`{"preferences": {"theme": "dark"}}` passes. An `admin` key fails `AllowedKeys`, and sending only `locale` fails `RequiredKeys`. A custom message for `allowed_keys` may name the keys it rejected with `:unexpected`.

<a name="dates-and-times"></a>
### Dates and times

| Rule | Passes |
| --- | --- |
| `Date` | A real calendar date, such as `2026-02-28` |
| `DateTime` | A timestamp with a UTC offset, such as `2026-02-28T09:30:00Z`, which a `time.Time` field reads |
| `DateFormat("02/01/2006")` | Text in one of the layouts, written as for `time.Parse` |
| `Timezone` | A time zone name, such as `America/Chicago` |
| `After("starts_on")`, `AfterOrEqual("starts_on")` | After another field's date or time, or on or after it |
| `Before("ends_on")`, `BeforeOrEqual("ends_on")` | Before another field's date or time, or on or before it |
| `DateEquals("starts_on")` | The same as another field's date or time |

A browser's `datetime-local` input sends local time without a UTC offset, such as `2026-02-28T09:30`, which a `time.Time` field can't read. Declare that field as a `string` with `rule.DateFormat("2006-01-02T15:04")`, and parse it in the handler.

<a name="formats"></a>
### Formats

| Rule | Passes |
| --- | --- |
| `Email` | An email address |
| `URL` | An `http` or `https` URL |
| `URLSchemes("https", "wss")` | A URL with one of the schemes |
| `UUID`, `UUIDVersion(7)` | A UUID in its hyphenated form, or one of version 7 |
| `ULID` | A ULID |
| `IP`, `IPv4`, `IPv6` | An IP address |
| `MACAddress` | A MAC address |
| `HexColor` | A color such as `#1e90ff` |
| `JSON` | JSON text |
| `Base64` | Padded Base64 text |
| `Regex("^[A-Z]{3}$")` | Text that matches the pattern |
| `NotRegex("(?i)admin")` | Text that doesn't match the pattern |

Patterns use Go's `regexp` syntax, which has no lookarounds or backreferences.

<a name="files"></a>
### Files

Declare an upload as a `*web.Upload` field. The file rules judge a file by its bytes, not by the type the browser claims:

| Rule | Passes |
| --- | --- |
| `File` | An uploaded file |
| `Image` | A JPEG, PNG, GIF, BMP, or WebP image |
| `Mimes("pdf", "zip")` | A file in one of these formats, named by extension |
| `MIMETypes("video/*")` | A file of one of these MIME types. `video/*` passes any video |
| `Extensions("csv")` | A file whose name has one of these extensions |
| `Max(2048)` | A file of at most 2,048 kilobytes |

```go
type UpdateAvatar struct {
	Avatar *web.Upload `json:"avatar"`
}

func (UpdateAvatar) Rules() validation.Rules {
	return validation.Rules{
		"avatar": {rule.Required, rule.Image, rule.Max(2048)},
	}
}
```

The client chooses a file's name, so `Extensions` alone doesn't prove the format. Pair it with `Mimes`.

<a name="database-records"></a>
### Database records

`Unique` checks that no row of a table already has the submitted value, such as an email address that's taken. `Exists` checks that a row does, such as a team the user picked. Pass the table's name, then the column's:

```go
type StoreMember struct {
	Email  string  `json:"email"`
	TeamID int64   `json:"team_id"`
	TagIDs []int64 `json:"tag_ids"`
}

func (StoreMember) Rules() validation.Rules {
	return validation.Rules{
		"email":     {rule.Required, rule.Email, rule.Unique("users", "email")},
		"team_id":   {rule.Required, rule.Exists("teams", "id")},
		"tag_ids":   {rule.Max(20)},
		"tag_ids.*": {rule.Exists("tags", "id")},
	}
}
```

The rules query the request's [database](database.md), and fail with the messages "The email has already been taken." and "The selected team id is invalid." To check each ID in a list, give the rule to the list's items, as `tag_ids.*` does above.

PostgreSQL and SQLite compare text exactly, so `Unique` lets `Taylor@example.com` sign up when `taylor@example.com` already has. Lowercase email addresses with `strings.ToLower` before you validate and store them.

<a name="ignoring-a-row"></a>
#### Ignoring a row

When users update their profile, their current email address is already in the `users` table, so a plain `Unique` rule reports it as taken. Build the rules from the request, where you know whose row it is, and skip that row with `Ignore`. This handler runs behind the [`auth` middleware](authentication.md), so it has a user:

```go
package profile

import (
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/models"
)

type UpdateProfile struct {
	Email string `json:"email"`
}

func (UpdateProfile) Rules(r *web.Request) (validation.Rules, error) {
	user := r.User[models.User]()

	return validation.Rules{
		"email": {rule.Required, rule.Email, rule.Unique("users", "email").Ignore(user.ID)},
	}, nil
}

func Update(r *web.Request) *web.Response {
	var form UpdateProfile
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	// Save the email address...

	return web.Back()
}
```

`Ignore` skips the row whose `id` column holds the value. A page that edits another record does the same with the ID from its URL, such as `r.PathValue("team")` on `PUT /teams/{team}`.

<a name="filtering-rows"></a>
#### Filtering rows

`Where` limits a `Unique` or `Exists` rule to the rows that match a [query's conditions](queries.md). This rule accepts only categories that aren't archived:

```go
"category_id": {rule.Required, rule.Exists("categories", "id").Where(func(q *db.Query) *db.Query {
	return q.WhereNull("archived_at")
})},
```

When the condition needs a value from the request, build the rules from the request. Here, an invitation's email must be unique within the team in the URL, not across all teams:

```go
package invitations

import (
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
)

type StoreInvitation struct {
	Email string `json:"email"`
}

func (StoreInvitation) Rules(r *web.Request) (validation.Rules, error) {
	team, err := r.PathInt("team")
	if err != nil {
		return nil, err
	}

	return validation.Rules{
		"email": {rule.Required, rule.Email, rule.Unique("members", "email").Where(func(q *db.Query) *db.Query {
			return q.Where("team_id", "=", team)
		})},
	}, nil
}

// POST /teams/{team}/invitations
func Store(r *web.Request) *web.Response {
	var form StoreInvitation
	if err := r.Validate(&form); err != nil {
		return web.Fail(err)
	}

	// Send the invitation...

	return web.Back().With("status", "Invitation sent.")
}
```

<a name="current-password"></a>
### Current password

`auth.CurrentPassword` checks that the field matches the logged-in user's password. Use it on forms that change a user's password or email address:

```go
type UpdatePassword struct {
	CurrentPassword string `json:"current_password"`
	Password        string `json:"password"`
}

func (UpdatePassword) Rules() validation.Rules {
	return validation.Rules{
		"current_password": {rule.Required, auth.CurrentPassword},
		"password":         {rule.Required, rule.Min(8), rule.Max(72), rule.Confirmed},
	}
}
```

The rule fails with "The password is incorrect." for a wrong password and for a guest. It reads the user from the session or a [request guard](authentication.md#authenticating-requests-without-a-session), so it works on routes that run either.

<a name="conditional-rules"></a>
## Conditional rules

These rules make a field required, or prohibited, depending on another field:

| Rule | Passes |
| --- | --- |
| `RequiredIf("delivery", "ship")` | Required when `delivery` is `ship` |
| `RequiredUnless("delivery", "pickup")` | Required unless `delivery` is `pickup` |
| `RequiredWith("phone", "email")` | Required when any of the fields isn't empty |
| `RequiredWithAll("phone", "email")` | Required when none of the fields is empty |
| `RequiredWithout("phone", "email")` | Required when any of the fields is empty |
| `RequiredWithoutAll("phone", "email")` | Required when all of the fields are empty |
| `RequiredIfAccepted("terms")`, `RequiredIfDeclined("terms")` | Required when the field is accepted, or declined |
| `ProhibitedIf("delivery", "pickup")` | Empty when `delivery` is `pickup` |
| `ProhibitedUnless("delivery", "ship")` | Empty unless `delivery` is `ship` |
| `ProhibitedIfAccepted("terms")`, `ProhibitedIfDeclined("terms")` | Empty when the field is accepted, or declined |
| `Prohibits("phone", "email")` | The other fields must be empty when this one isn't |
| `AcceptedIf("delivery", "ship")`, `DeclinedIf("delivery", "ship")` | Accepted, or declined, when `delivery` is `ship` |

The `Present` and `Missing` forms, `PresentIf`, `PresentUnless`, `PresentWith`, `PresentWithAll`, `MissingIf`, `MissingUnless`, `MissingWith`, and `MissingWithAll`, ask whether the request sent the field at all rather than whether it's empty.

For a condition these don't cover, add the rule with an `if`, as [Rules from the request](#rules-from-the-request) shows.

<a name="nested-objects-and-lists"></a>
## Nested objects and lists

Rule keys are paths through the input, with a dot between levels. A `*` stands for every item of a list:

```go
type StoreOrder struct {
	Email   string      `json:"email"`
	Address Address     `json:"address"`
	Items   []OrderItem `json:"items"`
}

type Address struct {
	Street  string `json:"street"`
	Country string `json:"country"`
}

type OrderItem struct {
	SKU      string `json:"sku"`
	Quantity int    `json:"quantity"`
}

func (StoreOrder) Rules() validation.Rules {
	return validation.Rules{
		"email":            {rule.Required, rule.Email},
		"address.street":   {rule.Required},
		"address.country":  {rule.Required, rule.Size(2)},
		"items":            {rule.Required, rule.Min(1)},
		"items.*.sku":      {rule.Required, rule.Distinct},
		"items.*.quantity": {rule.Required, rule.Between(1, 99)},
	}
}
```

Errors are keyed by the path the request sent, such as `items.2.quantity`, and the message names it too: "The items.2.quantity field must be between 1 and 99." [Labels](#custom-messages-and-labels) give it a friendlier name.

A rule that compares with another field may use a `*` in that field's path, and it stands for the same item. So `"items.*.price": {rule.GT("items.*.cost")}` compares each item's price with its own cost.

<a name="custom-messages-and-labels"></a>
## Custom messages and labels

Messages name a field by its path in lowercase words, so `last_name` and `lastName` both read "last name". To name fields yourself, or to replace a rule's message, give the struct a `Labels` method, a `Messages` method, or both:

```go
func (StorePost) Labels() validation.Labels {
	return validation.Labels{"body": "post body"}
}

func (StorePost) Messages() validation.Messages {
	return validation.Messages{
		"title.required":  "Every post needs a title.",
		"tags.*.distinct": "Tag #:position is listed twice.",
	}
}
```

A message key is the field's path and the rule's name in snake case, such as `max` for `rule.Max` and `required_if` for `rule.RequiredIf`. A rule's name alone, such as `required`, replaces its message for every field. Messages may use these placeholders:

| Placeholder | Replaced with |
| --- | --- |
| `:attribute` | The field's label. `:Attribute` and `:ATTRIBUTE` capitalize it |
| `:min`, `:max`, `:size`, `:value`, `:digits`, `:decimal` | The rule's limit |
| `:other`, `:date` | The label of the field that a rule compares with |
| `:format` | The layout of `DateFormat` |
| `:values` | The values a rule compares with |
| `:index`, `:position` | The index, from 0, or position, from 1, of the item that the key's first `*` stands for |

<a name="custom-rules"></a>
## Custom rules

When none of the built-in rules fits, you may write your own. A rule is any type with a `Validate(ctx context.Context, field validation.Field) error` method. Return `nil` when the field passes, and `field.Fail` with a message when it doesn't. Any other error, such as a failed query, means the rule couldn't decide, so validation stops and the request gets a `500`.

This rule passes a coupon code that exists and hasn't expired:

```go
package rules

import (
	"context"
	"time"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/validation"
)

type ValidCoupon struct{}

func (ValidCoupon) Validate(ctx context.Context, field validation.Field) error {
	exists, err := db.Table("coupons").
		Where("code", "=", field.String()).
		Where("expires_at", ">", time.Now()).
		Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return field.Fail("The :attribute isn't a valid coupon.")
	}

	return nil
}
```

`ctx` is the request's context, so `db.Table` queries the request's database, inside its transaction when it has one. Use the rule in a form's rules like a built-in one, as in `"coupon": {rule.Required, rules.ValidCoupon{}}`.

For a check that only one form needs, `rule.Func` turns a function into a rule:

```go
"username": {rule.Func(func(ctx context.Context, field validation.Field) error {
	if field.String() == "admin" {
		return field.Fail("The :attribute is reserved.")
	}

	return nil
})},
```

Like the built-in rules, a custom rule doesn't run on a field that's missing or empty. To check those values too, give the rule an `Implicit() bool` method that returns `true`. A number from a form arrives as text, so read the value with `field.String`, `field.Number`, or `field.File`, and another field with `field.Other("starts_on")`.

To let a form replace your rule's message, return a `*validation.Failure` with a name in `Rule`. A form's `Messages` then reaches it as it does a built-in rule, such as `"coupon.coupon"` or `"coupon"`. `Replace` fills in placeholders of your own:

```go
return &validation.Failure{
	Rule:    "coupon",
	Message: "The :attribute must start with :prefix.",
	Replace: map[string]string{"prefix": "SAVE"},
}
```

<a name="validating-data-without-a-request"></a>
### Validating data without a request

To check input that didn't come from a request, such as a row of an imported CSV file, build a `validation.Validator` and pass it the data. `Type` names the struct the data binds to, so the rules' keys are checked against its fields. `Unique` and `Exists` query the database that `ctx` carries:

```go
package imports

import (
	"context"
	"reflect"

	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
)

type ImportedUser struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (ImportedUser) Rules() validation.Rules {
	return validation.Rules{
		"name":  {rule.Required, rule.Max(255)},
		"email": {rule.Required, rule.Email, rule.Unique("users", "email")},
	}
}

func checkRow(ctx context.Context, row []string) (validation.Errors, error) {
	validator := validation.Validator{Rules: ImportedUser{}.Rules()}

	return validator.Validate(ctx, validation.Input{
		Data: map[string]any{"name": row[0], "email": row[1]},
		Type: reflect.TypeFor[ImportedUser](),
	})
}
```

`Validate` returns the fields that failed, in the order the struct declares them, and an empty list when the row passes. Each `validation.FieldError` holds a field's path and messages. `Validate` doesn't fill the struct, so build it from the data once the row passes.

<a name="testing"></a>
## Testing

`AssertInvalid` checks that validation failed for each of the fields, whether the response is a `422` or a redirect back to a form, and `AssertInvalidMessage` checks that one of a field's messages contains the text. `AssertValid` checks that validation passed. For a form that puts its errors in a [named bag](#pages-with-several-forms), check them with `AssertInvalidIn("login", "email")`, `AssertInvalidMessageIn`, and `AssertValidIn("login")`, because `AssertInvalid`, `AssertInvalidMessage`, and `AssertValid` read only the default bag:

```go
package feature_test

import (
	"net/url"
	"testing"

	"app/tests"
)

func TestPostsNeedATitle(t *testing.T) {
	client := tests.New(t)

	client.Post("/posts", url.Values{"body": {"A post about Go."}}).
		AssertInvalid("title").
		AssertInvalidMessage("title", "is required").
		AssertValid("body")

	client.PostJSON("/posts", map[string]any{"title": ""}).
		AssertStatus(422).
		AssertJSONPath("errors.title", []string{"The title field is required."})
}
```
