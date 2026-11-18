// Package slack builds Slack messages with Block Kit, and posts them as
// notifications.
//
// Many teams watch Slack for deploys, payments, and alerts, so a
// notification can post there through [Channel]. A [Message] holds blocks,
// such as a [Section] and [Actions]:
//
//	slack.Message{
//		Text: slack.Markdownf("%s was deployed", site.Name),
//		Blocks: []slack.Block{
//			slack.Header{Text: "Deployment finished"},
//			slack.Section{Text: slack.Markdownf("Deployed `%s` to *%s*.", commit, site.Name)},
//			slack.Actions{Elements: []slack.Element{slack.Button{Label: "View deployment", URL: url, Style: slack.Primary}}},
//		},
//	}
//
// Text from your users goes through [Escape] or [Markdownf], so it can't
// mention a whole channel or add links. [Mention], [Link], and [Date]
// build markup.
package slack

import (
	"cmp"
	"context"
	"log/slog"

	"github.com/laravel/go-framework/internal/scope"
)

// A Recorder receives what the application would post to Slack, in place
// of Slack, such as slacktest.Fake.
type Recorder interface {
	// Record receives one post. Requests may record at the same time.
	Record(post Post)
}

// A Post is a message on its way to Slack, as a [Recorder] receives it.
type Post struct {
	// Route is where a notification's message goes.
	Route Route
	// Message is the message, checked against Slack's limits.
	Message Message
}

// Options describe a [Bot].
type Options struct {
	// Recorder receives every post in place of Slack, as a test's fake
	// does. Nil posts to Slack.
	Recorder Recorder
	// Logger receives a debug line for each message posted. Nil means
	// [slog.Default].
	Logger *slog.Logger
}

// A Bot is the application's Slack app: it posts messages. laravel.New
// builds the application's, and [Channel] posts through the bot of the
// application in its ctx.
type Bot struct {
	recorder Recorder
	logger   *slog.Logger
}

// New returns the bot that options describe.
func New(options Options) (*Bot, error) {
	return &Bot{recorder: options.Recorder, logger: cmp.Or(options.Logger, slog.Default())}, nil
}

// from returns the bot of the application that ctx carries. function names
// the exported function that needed it, for the panic.
func from(ctx context.Context, function string) *Bot {
	return scope.Get[interface{ Slack() *Bot }](ctx, function).Slack()
}
