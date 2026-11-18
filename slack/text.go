package slack

import (
	"fmt"
	"strings"
	"time"
)

// Markdown is text in Slack's markdown, mrkdwn, that Laravel sends as it
// is: *bold*, _italic_, `code`, and markup such as mentions and links. A
// message's markdown fields take it, so text you write, such as
// "Invoice *#42* is paid.", is markdown already.
//
// Text from anywhere else, such as a customer's name, goes through
// [Escape] or [Markdownf], which escape &, <, and >, so a customer named
// <!channel> can't notify a whole channel. Never convert text that users
// wrote with Markdown(name).
type Markdown string

// Escape returns text as markdown that Slack shows as it is, with the
// three characters Slack reads as markup, &, <, and >, escaped.
func Escape(text string) Markdown {
	return Markdown(escaper.Replace(text))
}

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// Markdownf formats markdown like [fmt.Sprintf], escaping each argument
// unless it's [Markdown]:
//
//	text := slack.Markdownf("*%s* replied to %s", name, slack.Mention("U0123ABC"))
//
// The format is markdown you write, so it isn't escaped. Each argument is
// escaped after its verb formats it, so %8s pads <b> to eight characters
// and then escapes it.
func Markdownf(format string, args ...any) Markdown {
	escaped := make([]any, len(args))
	for i, arg := range args {
		escaped[i] = escaping{arg}
	}

	return Markdown(fmt.Sprintf(format, escaped...))
}

// escaping formats a Markdownf argument with its verb, then escapes it
// unless it's Markdown.
type escaping struct {
	value any
}

func (e escaping) Format(f fmt.State, verb rune) {
	formatted := fmt.Sprintf(fmt.FormatString(f, verb), e.value)
	if _, ok := e.value.(Markdown); !ok {
		formatted = escaper.Replace(formatted)
	}
	_, _ = f.Write([]byte(formatted))
}

// Mention returns a mention of the Slack user with this ID, such as
// U0123ABCDEF, which notifies them.
func Mention(userID string) Markdown {
	return Markdown("<@" + linkPart(userID) + ">")
}

// Link returns a link to url, labeled with label, which is escaped.
func Link(url, label string) Markdown {
	return Markdown("<" + linkPart(url) + "|" + escaper.Replace(label) + ">")
}

// Date returns t as a date and time that each reader sees in their own
// time zone, such as "Oct 30th at 4:05 PM". Clients that can't show it
// read it in UTC instead.
func Date(t time.Time) Markdown {
	return Markdown(fmt.Sprintf("<!date^%d^{date_short_pretty} at {time}|%s>", t.Unix(), t.UTC().Format("2006-01-02 15:04 UTC")))
}

// linkPart keeps a value from closing the <...> it sits in or starting a
// label.
func linkPart(value string) string {
	return strings.NewReplacer("|", "%7C", "<", "%3C", ">", "%3E").Replace(value)
}
