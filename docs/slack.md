# Slack

- [Introduction](#introduction)
- [Setting up a Slack app](#setting-up-a-slack-app)
- [Routing notifications](#routing-notifications)
- [Writing messages](#writing-messages)
    - [Text and escaping](#text-and-escaping)
    - [Blocks](#blocks)
    - [Message options](#message-options)
    - [Slack's limits](#slacks-limits)
- [Buttons and menus](#buttons-and-menus)
    - [Receiving interactions](#receiving-interactions)
    - [Writing actions](#writing-actions)
    - [Menus](#menus)
    - [Replying to the user](#replying-to-the-user)
- [Posting to your users' workspaces](#posting-to-your-users-workspaces)
    - [Distributing your app](#distributing-your-app)
    - [Adding the app to a workspace](#adding-the-app-to-a-workspace)
    - [Routing to an installation](#routing-to-an-installation)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Many teams already watch Slack for deploys, payments, and alerts, so it's often the best place to tell them something happened. Laravel sends [notifications](notifications.md) to Slack as [Block Kit](https://docs.slack.dev/block-kit) messages, with sections, fields, images, and buttons. A button may also run your code when someone clicks it, such as to refund an invoice from the message that reports the payment.

Say your application has a `Team` model. This notification tells a team that their site was deployed:

```go
// notifications/deployed.go
package notifications

import (
	"github.com/laravel/go-framework/notification"
	"github.com/laravel/go-framework/slack"

	"app/models"
)

type Deployed struct {
	Site   string
	Commit string
	URL    string
}

func (n Deployed) Messages(team *models.Team) (notification.Messages, error) {
	return notification.Messages{
		Channels: []any{slack.Message{
			Text: slack.Markdownf("%s was deployed", n.Site),
			Blocks: []slack.Block{
				slack.Header{Text: "Deployment finished"},
				slack.Section{Text: slack.Markdownf("Deployed `%s` to *%s*.", n.Commit, n.Site)},
				slack.Actions{Elements: []slack.Element{
					slack.Button{Label: "View deployment", URL: n.URL, Style: slack.Primary},
				}},
			},
		}},
	}, nil
}
```

You send it like any other notification, as in `notification.Send(r, notifications.Deployed{...}, &team)`, once you've [set up a Slack app](#setting-up-a-slack-app) and given the team a [Slack route](#routing-notifications).

<a name="setting-up-a-slack-app"></a>
## Setting up a Slack app

Before you send Slack messages, create a Slack app. The app is the bot that posts your messages, and its token goes in `SLACK_BOT_TOKEN`. To post to your own workspace, such as alerts for your team:

1. Open [Your Apps](https://api.slack.com/apps), select **Create New App**, then **From scratch**. Name the app and pick your workspace.
2. Open **OAuth & Permissions**. Under **Bot Token Scopes**, add `chat:write`.
3. Select **Install to Workspace**, then **Allow**.
4. Copy the **Bot User OAuth Token**, which starts with `xoxb-`, into `SLACK_BOT_TOKEN`.
5. Invite the app to each channel it posts to, by typing `/invite @YourApp` in the channel.

To post to any public channel without an invitation, add the `chat:write.public` scope too. Private channels always need the invitation.

Laravel reads the token into `cfg.Slack.BotToken`, from `SLACK_BOT_TOKEN`, or from `SLACK_BOT_USER_OAUTH_TOKEN` when `SLACK_BOT_TOKEN` isn't set. When your messages have buttons or menus, you'll also set `SLACK_SIGNING_SECRET`, as [Receiving interactions](#receiving-interactions) describes. To let other workspaces add your app, you'll set `SLACK_CLIENT_ID` and `SLACK_CLIENT_SECRET` as well, as [Distributing your app](#distributing-your-app) describes.

<a name="routing-notifications"></a>
## Routing notifications

A notifiable has a `SlackRoute` method that says where its Slack messages go. Say your teams table has a `slack_channel_id` column, which is empty for a team that hasn't picked a channel:

```go
// models/team.go
func (t Team) SlackRoute() slack.Route {
	return slack.Route{Channel: t.SlackChannelID}
}
```

When `SlackRoute` returns a route without a channel or a webhook, as it does here for a team without a channel, the notifiable doesn't receive Slack messages.

`Channel` takes a channel ID, such as `C0123ABCDEF`, or a name, such as `#ops`. Prefer IDs, because they still work after someone renames the channel. You'll find a channel's ID at the bottom of its details in Slack. A user ID, such as `U0123ABCDEF`, posts to the user's direct messages with your app, once you turn on the **Messages Tab** under **App Home**.

A route with a `Webhook` posts to an [incoming webhook](https://docs.slack.dev/messaging/sending-messages-using-incoming-webhooks) instead, which needs no token, as in `slack.Route{Webhook: t.SlackWebhookURL}`. Each webhook posts to the one channel you chose when you created it. A route that prints, such as in a failed test, never shows its token or webhook URL.

<a name="writing-messages"></a>
## Writing messages

A notification posts to Slack by adding a `slack.Message` to its `Channels`. A message starts with its text. Slack shows the text in desktop and mobile notifications, and screen readers read it in place of the blocks, so make it say what the blocks say:

```go
message := slack.Message{Text: "Invoice #42 was paid by Taylor"}
```

<a name="text-and-escaping"></a>
### Text and escaping

Slack reads `&`, `<`, and `>` as markup. For example, `<!channel>` notifies a whole channel, and `<https://example.com|click>` is a link. A message's text, a section's text, and its fields are `slack.Markdown`, which Laravel sends as it is, so text you write may use Slack's formatting, such as `*bold*`, `_italic_`, and `` `code` ``.

Text from anywhere else, such as a customer's name, must be escaped, so a customer who names themselves `<!channel>` can't notify your whole channel. Go won't put a `string` variable in a `Markdown` field, so build markdown with these functions:

| Function | Returns |
| --- | --- |
| `slack.Escape(text)` | The text with `&`, `<`, and `>` escaped |
| `slack.Markdownf("*%s* paid", name)` | Markdown formatted like `fmt.Sprintf`, with each argument escaped unless it's `slack.Markdown` |
| `slack.Mention(userID)` | A mention that notifies the user, as in `<@U0123ABCDEF>` |
| `slack.Link(url, label)` | A link with an escaped label |
| `slack.Date(t)` | A date and time that each reader sees in their own time zone |

Combine them with `Markdownf`:

```go
text := slack.Markdownf(
	"%s deployed %s at %s",
	slack.Mention("U0123ABCDEF"),
	slack.Link("https://forge.test", "forge.test"),
	slack.Date(date.Now(ctx)),
)
```

To send markup of your own, such as `<!here>`, convert a constant, as in `slack.Markdown("<!here> The deploy failed.")`. Never convert text that users wrote.

<a name="blocks"></a>
### Blocks

A message's `Blocks` lay it out from top to bottom:

```go
message := slack.Message{
	Text: "Invoice #42 was paid",
	Blocks: []slack.Block{
		slack.Header{Text: "Invoice paid"},
		slack.Section{
			Text:      "Taylor paid invoice *#42*.",
			Fields:    []slack.Field{{Label: "Amount", Value: "$1,200"}, {Label: "Plan", Value: "Pro"}},
			Accessory: slack.Image{URL: "https://example.com/avatars/taylor.png", AltText: "Taylor"},
		},
		slack.Divider{},
		slack.Image{URL: "https://example.com/charts/revenue.png", AltText: "Revenue this month"},
		slack.Actions{Elements: []slack.Element{
			slack.Button{Label: "View invoice", URL: "https://example.com/invoices/42", Style: slack.Primary},
			slack.Button{Label: "Billing", URL: "https://example.com/billing"},
		}},
		slack.Context{Elements: []slack.ContextElement{slack.Markdown("Sent by Example")}},
	},
}
```

| Block | Shows |
| --- | --- |
| `slack.Header` | Large, bold, plain text |
| `slack.Section` | Markdown text, up to ten fields in two columns, and an accessory beside them: a button, a menu, or an image |
| `slack.Divider` | A line between blocks |
| `slack.Image` | An image, with a `Title` above it when you set one |
| `slack.Actions` | Buttons and menus side by side |
| `slack.Context` | Small text and images, such as `slack.Image{...}` next to `slack.Markdown("Deployed by Taylor")` |
| `slack.JSONBlock` | Any block, written as Slack's JSON, for blocks without a type here, such as `rich_text` |

A `slack.Button` with a `URL` opens the URL, and one with an `Action` runs [your code](#writing-actions). `Style: slack.Primary` shows a button in green and `slack.Danger` in red. `Confirm: &slack.Confirm{Text: "Refund $1,200?"}` asks before the click counts.

To preview a message while you design it, print the link that `message.BuilderURL()` returns. It opens Slack's Block Kit Builder with the message's blocks.

<a name="message-options"></a>
### Message options

A message has a few fields besides its blocks. `Thread` replies in the thread of the message with that timestamp, and `ReplyBroadcast` shows the reply in the channel too. `HideLinkPreviews` and `HideMediaPreviews` turn off Slack's previews of links and media.

To post under another name or icon, such as a "Deploy bot" with a rocket, set `Username`, `IconEmoji` to `":rocket:"`, or `IconURL`. These need the `chat:write.customize` scope, and webhooks ignore them.

<a name="slacks-limits"></a>
### Slack's limits

Slack refuses messages over its Block Kit limits, such as 50 blocks a message, 3,000 characters of section text, and 75 characters in a button's label. Laravel checks each message against these limits as the notification builds it, before it sends anything, so a message over a limit fails in your tests rather than only in production. The error names the block:

```text
slack: the message can't be sent: block 3 (section): text has 3,214 characters; Slack allows 3,000
```

When Slack refuses a message for another reason, the send fails with Slack's error, such as `channel_not_found` or `not_in_channel`, as a `*slack.RefusedError`. A [queued notification](notifications.md#queueing-notifications) retries a rate limit or an outage at Slack, and fails without another try for an error that won't go away.

<a name="buttons-and-menus"></a>
## Buttons and menus

Some messages ask for a response, such as a payment alert with a **Refund** button or an incident with a menu to set its priority. When someone clicks a button or picks from a menu, Slack sends a request to your application. Laravel checks that Slack signed the request, then runs the button's action, which may update the message or reply to the person who clicked.

<a name="receiving-interactions"></a>
### Receiving interactions

1. Mount `slack.Interactions` in your API routes, in `routes/api.go`, whose routes skip CSRF protection:

    ```go
    route.Handle("POST /slack/interactions", slack.Interactions{})
    ```

2. In your app's settings, open **Interactivity & Shortcuts** and turn on **Interactivity**. Set the **Request URL** to the route's URL, such as `https://example.com/api/slack/interactions`. If **Socket Mode** is enabled, turn it off under **Settings** first, because `slack.Interactions` receives requests over HTTP.
3. Copy the **Signing Secret** from **Basic Information** into `SLACK_SIGNING_SECRET`.

`slack.Interactions` is a standard `http.Handler`, so it reads the request's body itself and checks its signature against the exact bytes Slack sent. It answers a request that Slack didn't sign, or whose timestamp is more than five minutes from the server's clock, with a `401`, and answers every request with a `500` until `SLACK_SIGNING_SECRET` is set.

Slack waits only three seconds for an answer, so `slack.Interactions` queues each action and answers straight away. Each click becomes a `laravel.slack.action` job on the queue's default connection and queue, encrypted with your application key, since it holds the URL that answers the click. [Run a queue worker](queues.md#running-the-worker) that works that queue, or set `QUEUE_CONNECTION=sync` in development, which runs each action during the request.

<a name="writing-actions"></a>
### Writing actions

An action is a type whose fields are its data, with a `Handle` method that receives the `ctx` and a `*slack.Interaction`. Say your users table has a `slack_id` column and an `is_admin` column, and your invoices table has a nullable `refunded_at` column. This action refunds an invoice when an admin clicks its button:

```go
// actions/refund.go
package actions

import (
	"context"
	"database/sql"
	"errors"

	"github.com/laravel/go-framework/date"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/slack"

	"app/models"
)

type Refund struct {
	InvoiceID int64 `json:"invoice_id"`
}

func (a Refund) Handle(ctx context.Context, interaction *slack.Interaction) error {
	user, err := model.Query[models.User]().Where("slack_id", "=", interaction.UserID).First(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return interaction.Reply(ctx, slack.Message{Text: "Connect your Slack account to refund invoices."})
	}
	if err != nil {
		return err
	}
	if !user.IsAdmin {
		return interaction.Reply(ctx, slack.Message{Text: "Only admins can refund invoices."})
	}

	if _, err := db.Table("invoices").Where("id", "=", a.InvoiceID).Update(ctx, db.Values{"refunded_at": date.Now(ctx)}); err != nil {
		return err
	}

	return interaction.Update(ctx, slack.Message{
		Text: slack.Markdownf("Invoice #%d refunded by %s", a.InvoiceID, slack.Mention(interaction.UserID)),
	})
}
```

List a value of each action type in your application's options, in `bootstrap/app.go`, so the worker can find an action by its name:

```go
SlackActions: []slack.Action{actions.Refund{}},
```

A [package](packages.md) adds its actions with `app.SlackActions` in its `Register` method.

Put the action in a button, and Slack sends it back with each click:

```go
slack.Button{
	Label:   "Refund",
	Action:  actions.Refund{InvoiceID: 42},
	Style:   slack.Danger,
	Confirm: &slack.Confirm{Text: "Refund $1,200?"},
}
```

The message stores the action's fields as JSON, so keep them to IDs and load the rest in `Handle`. A button holds up to 2,000 characters of them, a menu option 150, and a users or conversations menu 255, counting the action's name. A message over those limits fails like any message over [Slack's limits](#slacks-limits). Nobody can change the fields, because Slack signs each request, but anyone who can see the message can click the button. Always check in `Handle` that the person who clicked may do what the action does, as `Refund` does above.

The action runs in a queued job, encrypted with your application key, because the interaction holds the URL that replies go to. When `Handle` returns an error, the job fails as other jobs do. Slack sends the action's name back with each click: the type's package path and name, such as `app/actions.Refund`. Before you move or rename an action, give it an `ActionName() string` method that returns its old name. Otherwise the buttons in messages you've already sent stop working. A click on an action that isn't listed, or whose fields no longer decode, gets an answer and nothing else, and Laravel logs a warning.

<a name="menus"></a>
### Menus

A `slack.Select` lists options, each with an action of the same type, and picking an option runs its action. Say your application has a `SetPriority` action, written like `Refund`, whose fields are an `IncidentID` and a `Level`:

```go
priority := slack.Select{Placeholder: "Set priority", Options: []slack.Option{
	{Label: "Low", Action: actions.SetPriority{IncidentID: 7, Level: "low"}},
	{Label: "High", Action: actions.SetPriority{IncidentID: 7, Level: "high"}},
}}
```

| Element | Shows | The action reads |
| --- | --- | --- |
| `slack.Select` | A menu of your options, up to 100 | The picked option's action |
| `slack.Overflow` | A "⋯" button that opens up to five options | The picked option's action |
| `slack.UsersSelect` | A menu of the workspace's users | `interaction.SelectedUser` |
| `slack.ConversationsSelect` | A menu of channels and conversations | `interaction.SelectedConversation` |

Put menus in an `Actions` block, or beside a section's text as its `Accessory`.

<a name="replying-to-the-user"></a>
### Replying to the user

The `*slack.Interaction` replies through a URL that Slack sends with each click, so it needs no token. It also holds who clicked, as `UserID` and `TeamID`, and where, as `ChannelID` and `MessageTS`:

| Method | Does |
| --- | --- |
| `Reply(ctx, message)` | Posts a message that only the person who clicked can see |
| `Update(ctx, message)` | Replaces the message that holds the button or menu |
| `Delete(ctx)` | Deletes the message that holds the button or menu |

Slack accepts up to five replies to a click, within 30 minutes of it. To post after that, send a notification.

<a name="posting-to-your-users-workspaces"></a>
## Posting to your users' workspaces

A platform that notifies its customers, such as with deployment messages in each team's channel, needs its app in each customer's workspace. Each customer adds your app through Slack's OAuth flow, which gives your application a bot token for their workspace.

<a name="distributing-your-app"></a>
### Distributing your app

1. In your app's settings, open **OAuth & Permissions**. Under **Redirect URLs**, add your callback URL, such as `https://example.com/slack/callback`. It must use HTTPS.
2. Add the bot token scopes your app needs, such as `chat:write` and `incoming-webhook`. With `incoming-webhook`, the person who adds the app picks a channel on Slack's consent screen.
3. Open **Manage Distribution** and activate public distribution. Other workspaces can then add your app without a listing in the Slack Marketplace.
4. Copy the **Client ID** and **Client Secret** from **Basic Information** into `SLACK_CLIENT_ID` and `SLACK_CLIENT_SECRET`.

Laravel reads them into `cfg.Slack.ClientID` and `cfg.Slack.ClientSecret`.

<a name="adding-the-app-to-a-workspace"></a>
### Adding the app to a workspace

Two handlers add the app: one that sends the customer to Slack, and one that Slack sends them back to. The first stores a random `state` in the [session](session.md), and the second checks it, so another site can't connect its own workspace to your customer's team.

Say each user belongs to a team through a `TeamID` field, and your teams table has a `slack_channel_id` column and a nullable `text` column named `slack_bot_token`. The token posts as your app in the customer's workspace, so [encrypt it](encryption.md#encrypting-model-columns):

```go
// models/team.go
type Team struct {
	ID             int64                    `json:"id"`
	Name           string                   `json:"name"`
	SlackChannelID string                   `json:"slack_channel_id"`
	SlackBotToken  *crypt.Encrypted[string] `json:"-"`
	CreatedAt      time.Time                `json:"created_at"`
	UpdatedAt      time.Time                `json:"updated_at"`
}
```

`slack.AuthorizeURL` returns the address of Slack's consent screen, with your client ID, the scopes, and the state. After the customer allows the app, `slack.Install` trades the code that Slack sends back for the workspace's bot token and the channel the customer picked. The callback stores both on the team:

```go
// handlers/slackapp/slackapp.go
package slackapp

import (
	"crypto/rand"
	"net/http"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/slack"
	"github.com/laravel/go-framework/web"

	"app/models"
)

func Connect(r *web.Request) *web.Response {
	state := rand.Text()

	r.Session().Put("slack.state", state)

	return web.Redirect(slack.AuthorizeURL(r, state, "chat:write", "incoming-webhook"))
}

func Callback(r *web.Request) *web.Response {
	state, _ := r.Session().Pull("slack.state").(string)
	if state == "" || state != r.Query("state") {
		return web.Abort(http.StatusForbidden)
	}

	code := r.Query("code")
	if code == "" {
		return web.Abort(http.StatusBadRequest)
	}

	installation, err := slack.Install(r, code)
	if err != nil {
		return web.Fail(err)
	}

	team, err := model.Find[models.Team](r, r.User[models.User]().TeamID)
	if err != nil {
		return web.Fail(err)
	}

	err = model.Update(r, &team, db.Values{
		"slack_channel_id": installation.Webhook.ChannelID,
		"slack_bot_token":  installation.BotToken,
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect("/settings/notifications")
}
```

When the customer cancels, Slack sends them back with an `error` query parameter instead of a `code`, so the callback responds with a `400`. The `Installation` also holds the workspace's `TeamID` and `TeamName`, which you may store to show the customer which workspace they connected.

Register both handlers in your `web` routes, which provide the session, for signed-in users:

```go
// routes/web.go
route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
	route.Get("/slack/connect", slackapp.Connect)
	route.Get("/slack/callback", slackapp.Callback)
})
```

Then link to the first route with an **Add to Slack** button on your team's settings page:

```html
<a href="/slack/connect">Add to Slack</a>
```

<a name="routing-to-an-installation"></a>
### Routing to an installation

Route each team's notifications with its own token. A route's `Token` replaces `SLACK_BOT_TOKEN` for that route:

```go
// models/team.go
func (t Team) SlackRoute() slack.Route {
	if t.SlackBotToken == nil {
		return slack.Route{}
	}

	return slack.Route{Channel: t.SlackChannelID, Token: t.SlackBotToken.Value}
}
```

A team that hasn't added the app gets an empty route, so it doesn't receive Slack messages.

Teams often want their messages in another channel later, such as one they pick on your settings page. Store that channel's ID in `slack_channel_id` instead, and ask the team to invite your app to the channel with `/invite @YourApp`. A public channel needs no invitation when the app has the `chat:write.public` scope.

<a name="testing"></a>
## Testing

You'll want to check that the right teams hear about the right events without posting to a real workspace. A `slacktest.Fake` records each message in place of posting it. Make one with `slacktest.New`, and give it to `tests.New`:

```go
func TestDeployingNotifiesTheTeam(t *testing.T) {
	posts := slacktest.New(t)
	client := tests.New(t, laraveltest.RefreshDatabase, posts)

	// Create the team with its Slack channel...

	client.Post("/teams/1/deployments", nil).AssertOK()

	posts.AssertSent(func(post slack.Post) bool {
		return post.Route.Channel == "C0123ABCDEF" && strings.Contains(string(post.Message.Text), "was deployed")
	})
}
```

A message over [Slack's limits](#slacks-limits) fails the test, as it would fail a real send. Besides `AssertSent`, the fake has `AssertSentTimes(count)`, `AssertNothingSent()`, and `Sent()`, which returns each post in order.

The fake records the responses of [actions](#replying-to-the-user) too, in place of sending them to Slack. A response's `Response` is `slack.Replied`, `slack.Updated`, or `slack.Deleted`, and its route's `Channel` is the channel of the message that was clicked. So you may test an action without a click, by calling its `Handle` with an `Interaction` of your own. This test checks that the [`Refund`](#writing-actions) action turns away a user who isn't an admin:

```go
func TestOnlyAdminsCanRefundInvoices(t *testing.T) {
	posts := slacktest.New(t)
	client := tests.New(t, laraveltest.RefreshDatabase, posts)

	// Create a user who isn't an admin, with the Slack ID U0123ABCDEF...

	interaction := &slack.Interaction{UserID: "U0123ABCDEF", ChannelID: "C0123ABCDEF", MessageTS: "1700000000.000100"}
	if err := (actions.Refund{InvoiceID: 42}).Handle(client.Context(), interaction); err != nil {
		t.Fatal(err)
	}

	posts.AssertSent(func(post slack.Post) bool {
		return post.Response == slack.Replied && post.Message.Text == "Only admins can refund invoices."
	})
}
```

To test the route that receives clicks, send it the request that Slack sends: a form whose `payload` field holds the [`block_actions` payload](https://docs.slack.dev/reference/interaction-payloads/block_actions-payload) as JSON. Read the element's `action_id` and `value` from the message's JSON, as the HTTP client fake records it. Sign the request as Slack does: set `X-Slack-Request-Timestamp` to the time in Unix seconds, and `X-Slack-Signature` to `v0=` and the hex HMAC-SHA256 of `v0:`, the timestamp, `:`, and the body, keyed with your signing secret. Build it with `httptest.NewRequest`, and send it with [`client.Do`](testing.md#making-requests). Tests run actions on the `sync` queue, so the action has run by the time the response arrives. The [queue fake](queues.md#testing) records the click's job without running it, so your action doesn't run. To test what an action does alongside the queue fake, call its `Handle`.

The [notification fake](notifications.md#testing) records Slack messages with the rest of each notification too, and `notificationtest.Message[slack.Message](sent)` returns the message that was built, with `false` when the notifiable received none. To check the JSON that Slack receives, fake the [HTTP client](http-client.md#testing) instead, and read the body of the request to `slack.com/api/chat.postMessage`.

To test your callback without a real workspace, fake Slack's answer to `slack.com/api/oauth.v2.access` with the [HTTP client fake](http-client.md#testing). Then sign in, store a state in the session with [`WithSession`](session.md#testing), and visit the callback with the same state:

```go
func TestAddingTheAppStoresTheTeamsChannel(t *testing.T) {
	api := httpclienttest.New(t).Respond("slack.com/api/oauth.v2.access", httpclienttest.JSON(map[string]any{
		"ok":               true,
		"access_token":     "xoxb-test",
		"incoming_webhook": map[string]any{"channel_id": "C0123ABCDEF"},
	}))
	client := tests.New(t, laraveltest.RefreshDatabase, api)

	// Create a team and a user in it...

	client.ActingAs(&user).
		WithSession(map[string]any{"slack.state": "test-state"}).
		Get("/slack/callback?state=test-state&code=test-code").
		AssertRedirect("/settings/notifications")
}
```
