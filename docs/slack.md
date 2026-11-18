# Slack

- [Introduction](#introduction)
- [Setting up a Slack app](#setting-up-a-slack-app)
- [Routing notifications](#routing-notifications)
- [Writing messages](#writing-messages)
    - [Text and escaping](#text-and-escaping)
    - [Blocks](#blocks)
    - [Message options](#message-options)
    - [Slack's limits](#slacks-limits)
- [Testing](#testing)

<a name="introduction"></a>
## Introduction

Many teams already watch Slack for deploys, payments, and alerts, so it's often the best place to tell them something happened. Laravel sends [notifications](notifications.md) to Slack as [Block Kit](https://docs.slack.dev/block-kit) messages, with sections, fields, images, and buttons.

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

Laravel reads the token into `cfg.Slack.BotToken`, from `SLACK_BOT_TOKEN`, or from `SLACK_BOT_USER_OAUTH_TOKEN` when `SLACK_BOT_TOKEN` isn't set.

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
	slack.Date(time.Now()),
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

A `slack.Button` with a `URL` opens the URL. `Style: slack.Primary` shows a button in green and `slack.Danger` in red. `Confirm: &slack.Confirm{Text: "Refund $1,200?"}` asks before the click counts.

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

The [notification fake](notifications.md#testing) records Slack messages with the rest of each notification too, and `notificationtest.Message[slack.Message](sent)` returns the message that was built. To check the JSON that Slack receives, fake the [HTTP client](http-client.md#testing) instead, and read the body of the request to `slack.com/api/chat.postMessage`.
