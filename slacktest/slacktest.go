// Package slacktest records what an application posts to Slack, so a test
// can assert on it without posting to a real workspace. Give a [Fake] to
// laraveltest.New:
//
//	func TestDeployingNotifiesTheTeam(t *testing.T) {
//		posts := slacktest.New(t)
//		client := laraveltest.New(t, bootstrap.Options(), posts)
//
//		client.Post("/teams/1/deployments", nil).AssertOK()
//
//		posts.AssertSent(func(post slack.Post) bool {
//			return post.Route.Channel == "C0123ABCDEF" && strings.Contains(string(post.Message.Text), "was deployed")
//		})
//	}
//
// The fake records each message once it passes Slack's limits, so a
// message Slack would refuse fails the test as it would fail in production.
package slacktest

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/slack"
)

// A Fake records what the application posts to Slack in place of posting
// it. It's safe for concurrent use.
type Fake struct {
	t testing.TB

	mu    sync.Mutex
	posts []slack.Post
}

// New returns a fake that fails t when an assertion fails.
func New(t testing.TB) *Fake {
	return &Fake{t: t}
}

// Install makes the application that options describe record its Slack
// messages in f. laraveltest.New calls it.
func (f *Fake) Install(_ testing.TB, options *laravel.Options) {
	options.Slack = f
}

// Record records a post.
func (f *Fake) Record(post slack.Post) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.posts = append(f.posts, post)
}

// Sent returns the messages that notifications posted, and the responses
// that actions gave their clicks, in order. A response has its
// [slack.Post.Response] set.
func (f *Fake) Sent() []slack.Post {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]slack.Post(nil), f.posts...)
}

// AssertSent fails the test unless a posted message or an action's
// response matches match:
//
//	posts.AssertSent(func(post slack.Post) bool {
//		return post.Response == slack.Updated && strings.Contains(string(post.Message.Text), "refunded")
//	})
func (f *Fake) AssertSent(match func(post slack.Post) bool) {
	f.t.Helper()
	for _, post := range f.Sent() {
		if match(post) {
			return
		}
	}
	f.t.Errorf("slacktest: expected a matching Slack message to be posted, but none was. Posted:\n%s", describe(f.Sent()))
}

// AssertSentTimes fails the test unless exactly count messages and
// responses were posted.
func (f *Fake) AssertSentTimes(count int) {
	f.t.Helper()
	if sent := len(f.Sent()); sent != count {
		f.t.Errorf("slacktest: expected %d Slack messages to be posted, but %d were. Posted:\n%s", count, sent, describe(f.Sent()))
	}
}

// AssertNothingSent fails the test when any message or response was
// posted.
func (f *Fake) AssertNothingSent() {
	f.t.Helper()
	if sent := f.Sent(); len(sent) > 0 {
		f.t.Errorf("slacktest: expected no Slack message, but %d were posted:\n%s", len(sent), describe(sent))
	}
}

func describe(posts []slack.Post) string {
	if len(posts) == 0 {
		return "  (nothing)"
	}
	var lines []string
	for _, post := range posts {
		if post.Response != "" {
			lines = append(lines, fmt.Sprintf("  %s in %s: %q", post.Response, post.Route.Channel, post.Message.Text))
			continue
		}
		lines = append(lines, fmt.Sprintf("  to %s: %q", post.Route, post.Message.Text))
	}

	return strings.Join(lines, "\n")
}
