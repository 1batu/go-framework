# Validation

- [Introduction](#introduction)
- [Validation quickstart](#validation-quickstart)
    - [Defining the input](#defining-the-input)
    - [Optional fields](#optional-fields)
    - [Stopping on a field's first failure](#bail)
    - [Validation responses](#validation-responses)
- [Displaying errors and old input](#errors-and-old-input)
    - [Pages with several forms](#pages-with-several-forms)
- [Rules from the request](#rules-from-the-request)
- [Available rules](#rules)
    - [Presence and acceptance](#presence-and-acceptance)
    - [Text and choices](#text-and-choices)
    - [Sizes and numbers](#sizes-and-numbers)
    - [Dates and times](#dates-and-times)
    - [Formats](#formats)
    - [Files](#files)
    - [Database records](#database-records)
- [Conditional rules](#conditional-rules)
- [Nested objects and lists](#nested-objects-and-lists)
- [Custom messages and labels](#custom-messages-and-labels)
- [Custom rules](#custom-rules)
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
	"github.com/laravel/go-framework/routing"

	"app/handlers/posts"
)

func Web(route *routing.Router) {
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
	"github.com/laravel/go-framework/urls"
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

	post, err := store.CreatePost(r.Context(), form.Title, form.Body, form.Status)
	if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("posts.show", urls.Params{"post": post.ID})
}
```

`Validate` fills the struct and checks the input against the rules. When the input fails, it returns an error that you pass to `web.Fail` as it is, and Laravel answers as [Validation responses](#validation-responses) describes. Rules run in the order you write them, and [Available rules](#rules) lists every rule.

A `string` field accepts only text, and an `int` field accepts only whole numbers, so you don't need rules for the type. A value of the wrong type, such as `age=abc`, fails the rule that the field's type stands for, such as `integer` for an `int`, `numeric` for a `float64`, `boolean` for a `bool`, `list` for a slice, and `date` for a `time.Time`. The visitor sees that rule's message, such as "The age field must be an integer.", and the field's other rules don't run. So a [custom message](#custom-messages-and-labels) such as `"age.integer"` replaces the message for text in an `int` field.

A rule key that names no field of the struct, such as a misspelled `"tilte"`, panics the first time the form is validated, with the key in the message. Your tests catch it before a visitor does.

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

- A browser form on a route in the `web` group gets a redirect back to the previous page. The errors and the submitted input go in the session, so the form can [show them](#errors-and-old-input). Password fields are never kept.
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
	<form method="POST" action={ view.Route(ctx, "posts.store") }>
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

Some rules depend on the request, such as a name limit that's longer on a premium plan. Pass more rules to `Validate`. They run after the rules the struct declares for the same field:

```go
package teams

import (
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"

	"app/store"
)

type UpdateTeam struct {
	Name string `json:"name"`
}

func (UpdateTeam) Rules() validation.Rules {
	return validation.Rules{
		"name": {rule.Required},
	}
}

func Update(r *web.Request) *web.Response {
	team, err := store.FindTeam(r.Context(), r.PathValue("team"))
	if err != nil {
		return web.Fail(err)
	}

	limit := 50
	if team.Premium {
		limit = 255
	}

	var form UpdateTeam
	if err := r.Validate(&form, validation.Rules{"name": {rule.Max(limit)}}); err != nil {
		return web.Fail(err)
	}

	// ...
}
```

The same approach covers any rule that only applies sometimes. An `if` before the call is a conditional rule. It also covers a rule that needs a value from the request, such as the row that [`Unique`](#ignoring-a-row) should ignore.

To reject input for a reason no rule covers, fail with a `web.InputError` after validation. It answers the same way a failed rule does. `rule.Unique` checks the table before your insert, so two sign-ups with one email address that arrive at the same moment may both pass it. The unique index on the column refuses the second insert, and `db.IsUniqueViolation` lets you answer it as a validation error:

```go
_, err := r.DB().Table("users").InsertGetID(r.Context(), db.Values{"email": form.Email})
if db.IsUniqueViolation(err) {
	return web.Fail(&web.InputError{Fields: validation.Errors{
		{Field: "email", Messages: []string{"The email has already been taken."}},
	}})
}
if err != nil {
	return web.Fail(err)
}
```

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

`In` and `NotIn` also take the constants of a Go enum type. They compare each constant as a request sends it: its `MarshalText` form if the type has one, otherwise its number or string. So `rule.In(StatusDraft, StatusPublished)` on an `int` enum passes `0` and `1`, whatever the type's `String` method returns. The values in one call share a type, which the `rule.Scalar` constraint describes, so spread a `[]string` into `In` rather than a `[]any`.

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

A `time.Time` field reads only a timestamp with a UTC offset. A browser's `datetime-local` input sends local time without one, such as `2026-02-28T09:30`, so add the offset before you submit the form, or declare the field as a `string` with `rule.DateFormat("2006-01-02T15:04")` and parse it in the handler. A value the field can't read fails with "The starts at field must be a valid date."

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

The rules query the request's database, so they need `DATABASE_URL`. They fail with the messages "The email has already been taken." and "The selected team id is invalid."

Each rule checks one value. To check each ID in a list, give the rule to the list's items, as `tag_ids.*` above. Each item runs its own query, so for a list that may be long, check the IDs in the handler with one query instead: count the rows `WhereIn` finds, and compare the count with the list's length.

The comparison follows the column's collation. MySQL's default collation ignores case, so it finds `Taylor@example.com` when the row has `taylor@example.com`, while PostgreSQL and SQLite compare text exactly and would let both addresses sign up. Lowercase email addresses with `strings.ToLower` before you validate and store them.

<a name="ignoring-a-row"></a>
#### Ignoring a row

When users update their profile, their current email address is already in the `users` table, so a plain `Unique` rule reports it as taken. Add the rule in the handler, where you know whose row it is, and skip that row with `Ignore`:

```go
package profile

import (
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
)

type UpdateProfile struct {
	Email string `json:"email"`
}

func (UpdateProfile) Rules() validation.Rules {
	return validation.Rules{
		"email": {rule.Required, rule.Email},
	}
}

func Update(r *web.Request) *web.Response {
	userID, _ := session.Value[int64](r.Session(), "user_id")

	var form UpdateProfile
	err := r.Validate(&form, validation.Rules{
		"email": {rule.Unique("users", "email").Ignore(userID)},
	})
	if err != nil {
		return web.Fail(err)
	}

	// ...
}
```

`Ignore` skips the row whose `id` column holds the value. A page that edits another record does the same with the ID from its URL, such as `r.PathValue("team")` on `PUT /teams/{team}`.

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
| `:min`, `:max`, `:size`, `:value` | The rule's limit |
| `:other` | The label of the field that a rule compares with |
| `:values` | The values a rule compares with |
| `:index`, `:position` | The index, from 0, or position, from 1, of the item that the key's first `*` stands for |

<a name="custom-rules"></a>
## Custom rules

When none of the built-in rules fits, you may write your own. A rule is any type with a `Validate(ctx context.Context, field validation.Field) error` method. Return `nil` when the field passes, and `field.Fail` with a message when it doesn't. The context is the request's, and `field.DB()` is the request's database. Any other error stops validation and becomes a `500`, because the rule couldn't decide.

This rule passes a coupon code that exists and hasn't expired:

```go
package rules

import (
	"context"
	"time"

	"github.com/laravel/go-framework/validation"
)

type ValidCoupon struct{}

func (ValidCoupon) Validate(ctx context.Context, field validation.Field) error {
	exists, err := field.DB().Table("coupons").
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

Use it in a form's rules like a built-in rule, as in `"coupon": {rule.Required, rules.ValidCoupon{}}`. A rule that needs a dependency of your own, such as a client for another service, holds it in a field, and the handler passes the rule to `r.Validate` with the field set.

For a check that only one form needs, `rule.Func` turns a function into a rule:

```go
"username": {rule.Func(func(ctx context.Context, field validation.Field) error {
	if field.String() == "admin" {
		return field.Fail("The :attribute is reserved.")
	}

	return nil
})},
```

Like the built-in rules, a custom rule doesn't run on a field that's missing or empty. `field.Value` holds the value as the request sent it, so a number from a form is a string. `field.String`, `field.Number`, and `field.File` read it as the type you need.

<a name="testing"></a>
## Testing

`AssertInvalid` checks that validation failed for each of the fields, whether the response is a `422` or a redirect back to a form, and `AssertInvalidMessage` checks that one of a field's messages contains the text. `AssertValid` checks that validation passed:

```go
package posts_test

import (
	"net/url"
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
)

func TestPostsNeedATitle(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options())

	client.Post("/posts", url.Values{"body": {"A post about Go."}}).
		AssertInvalid("title").
		AssertInvalidMessage("title", "is required").
		AssertValid("body")

	client.PostJSON("/posts", map[string]any{"title": ""}).
		AssertStatus(422).
		AssertJSONPath("errors.title", []string{"The title field is required."})
}
```
