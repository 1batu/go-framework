package slack

import (
	"cmp"
	"strings"
)

// A Block is one block of a [Message]: a [Header], [Section], [Divider],
// [Image], [Context], or [Actions] block, or a [JSONBlock] for a block that
// has no type here.
type Block interface {
	// kind names the block in Slack's limit errors, such as section.
	kind() string
	wire() any
}

// An Element is a button, menu, or image, in an [Actions] block or beside
// a section's text as its accessory: a [Button], [Select], [Overflow],
// [UsersSelect], or [ConversationsSelect], or an [Image] in a section
// only.
type Element interface {
	element() any
}

// A ContextElement is one element of a [Context] block: [Markdown] or an
// [Image].
type ContextElement interface {
	contextElement() any
}

// text is a text object in Slack's JSON.
type text struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func plain(s string) *text {
	return &text{Type: "plain_text", Text: s}
}

func mrkdwn(m Markdown) *text {
	return &text{Type: "mrkdwn", Text: string(m)}
}

func (m Markdown) contextElement() any {
	return mrkdwn(m)
}

// A Header is large, bold, plain text, up to 150 characters.
type Header struct {
	Text string
}

func (Header) kind() string { return "header" }

func (h Header) wire() any {
	return struct {
		Type string `json:"type"`
		Text *text  `json:"text"`
	}{"header", plain(h.Text)}
}

// A Section holds markdown text, up to ten fields shown in two columns, and
// an accessory beside them: a button, a menu, or an image.
//
//	slack.Section{
//		Text:      slack.Markdownf("%s paid invoice *#42*.", customer.Name),
//		Fields:    []slack.Field{{Label: "Amount", Value: "$1,200"}, {Label: "Plan", Value: slack.Escape(plan)}},
//		Accessory: slack.Button{Label: "View", URL: "https://example.com/invoices/42"},
//	}
type Section struct {
	Text      Markdown
	Fields    []Field
	Accessory Element
}

// A Field is one of a section's fields: its label in bold, with its value
// under it.
type Field struct {
	Label Markdown
	Value Markdown
}

func (Section) kind() string { return "section" }

func (s Section) wire() any {
	section := struct {
		Type      string  `json:"type"`
		Text      *text   `json:"text,omitzero"`
		Fields    []*text `json:"fields,omitzero"`
		Accessory any     `json:"accessory,omitzero"`
	}{Type: "section"}
	if s.Text != "" {
		section.Text = mrkdwn(s.Text)
	}
	for _, field := range s.Fields {
		section.Fields = append(section.Fields, mrkdwn(field.markdown()))
	}
	if s.Accessory != nil {
		section.Accessory = s.Accessory.element()
	}

	return section
}

func (f Field) markdown() Markdown {
	return "*" + f.Label + "*\n" + f.Value
}

// A Divider is a line between blocks.
type Divider struct{}

func (Divider) kind() string { return "divider" }

func (Divider) wire() any {
	return struct {
		Type string `json:"type"`
	}{"divider"}
}

// An Image is an image at a public URL, with alternative text for screen
// readers, as a block of its own or as an element of a section or a
// context block. Only an image block shows a Title.
type Image struct {
	URL     string
	AltText string
	Title   string
}

func (Image) kind() string { return "image" }

func (i Image) wire() any {
	return struct {
		Type     string `json:"type"`
		ImageURL string `json:"image_url"`
		AltText  string `json:"alt_text"`
		Title    *text  `json:"title,omitzero"`
	}{"image", i.URL, i.AltText, i.title()}
}

func (i Image) title() *text {
	if i.Title == "" {
		return nil
	}

	return plain(i.Title)
}

func (i Image) element() any {
	return i.wire()
}

func (i Image) contextElement() any {
	return i.wire()
}

// A Context block shows small text and images, such as who sent the
// message.
type Context struct {
	Elements []ContextElement
}

func (Context) kind() string { return "context" }

func (c Context) wire() any {
	elements := make([]any, len(c.Elements))
	for i, element := range c.Elements {
		elements[i] = element.contextElement()
	}

	return struct {
		Type     string `json:"type"`
		Elements []any  `json:"elements"`
	}{"context", elements}
}

// An Actions block shows buttons and menus side by side.
type Actions struct {
	Elements []Element
}

func (Actions) kind() string { return "actions" }

func (a Actions) wire() any {
	elements := make([]any, len(a.Elements))
	for i, element := range a.Elements {
		elements[i] = element.element()
	}

	return struct {
		Type     string `json:"type"`
		Elements []any  `json:"elements"`
	}{"actions", elements}
}

// A JSONBlock is a block written as Slack's JSON, for blocks that have no
// type here, such as rich_text:
//
//	slack.JSONBlock{
//		"type":     "rich_text",
//		"elements": []any{map[string]any{"type": "rich_text_section", "elements": []any{map[string]any{"type": "text", "text": "v2.0"}}}},
//	}
//
// Laravel checks a JSON block only against the limit on the number of
// blocks.
type JSONBlock map[string]any

func (JSONBlock) kind() string { return "JSON" }

func (b JSONBlock) wire() any {
	return map[string]any(b)
}

// A Style colors a [Button].
type Style string

const (
	// Primary shows a button in green, for the action you expect. Use it
	// for one button in a block.
	Primary Style = "primary"
	// Danger shows a button in red, for an action that destroys something.
	Danger Style = "danger"
)

// A Button opens a URL, or runs an [Action] when someone clicks it:
//
//	slack.Button{Label: "View invoice", URL: "https://example.com/invoices/42", Style: slack.Primary}
//	slack.Button{Label: "Refund", Action: actions.Refund{InvoiceID: 42}, Style: slack.Danger, Confirm: &slack.Confirm{Text: "Refund $1,200?"}}
//
// A button has a URL or an Action, not both.
type Button struct {
	// Label is the button's plain text, up to 75 characters.
	Label string
	// URL is the page the button opens in the browser.
	URL string
	// Action runs when someone clicks the button. Its fields travel in
	// the message, up to 2,000 characters of JSON.
	Action Action
	Style  Style
	// Confirm asks for confirmation before the click counts.
	Confirm *Confirm
}

func (b Button) element() any {
	button := struct {
		Type     string `json:"type"`
		Text     *text  `json:"text"`
		URL      string `json:"url,omitzero"`
		ActionID string `json:"action_id,omitzero"`
		Value    string `json:"value,omitzero"`
		Style    Style  `json:"style,omitzero"`
		Confirm  any    `json:"confirm,omitzero"`
	}{Type: "button", Text: plain(b.Label), URL: b.URL, Style: b.Style, Confirm: b.Confirm.wire()}
	if b.Action != nil {
		action := encode(b.Action)
		button.ActionID = actionID(action.name, "button", action.json)
		button.Value = action.json
	}

	return button
}

// A Select is a menu of options, each running its action when someone
// picks it. Every option's action has the same type:
//
//	slack.Select{Placeholder: "Set priority", Options: []slack.Option{
//		{Label: "Low", Action: actions.SetPriority{IncidentID: 7, Level: "low"}},
//		{Label: "High", Action: actions.SetPriority{IncidentID: 7, Level: "high"}},
//	}}
type Select struct {
	// Placeholder shows until someone picks an option.
	Placeholder string
	// Options are the menu's options, up to 100.
	Options []Option
}

// An Overflow is the "⋯" menu: a button that opens up to five options,
// each running its action when someone picks it. Every option's action has
// the same type.
type Overflow struct {
	Options []Option
}

// An Option is one option of a [Select] or an [Overflow] menu.
type Option struct {
	// Label is the option's plain text, up to 75 characters.
	Label string
	// Action runs when someone picks the option. Its fields travel in the
	// message, up to 150 characters of JSON.
	Action Action
}

func (s Select) element() any {
	return choices("static_select", s.Placeholder, s.Options)
}

func (o Overflow) element() any {
	return choices("overflow", "", o.Options)
}

// choices is a menu of options in Slack's JSON. Its action ID differs
// between menus with different options, as Slack requires in one block.
func choices(kind, placeholder string, options []Option) any {
	type option struct {
		Text  *text  `json:"text"`
		Value string `json:"value"`
	}
	menu := struct {
		Type        string   `json:"type"`
		ActionID    string   `json:"action_id"`
		Options     []option `json:"options"`
		Placeholder *text    `json:"placeholder,omitzero"`
	}{Type: kind}
	if placeholder != "" {
		menu.Placeholder = plain(placeholder)
	}
	name := ""
	values := make([]string, len(options))
	for i, o := range options {
		action := encode(o.Action)
		name, values[i] = cmp.Or(name, action.name), action.json
		menu.Options = append(menu.Options, option{Text: plain(o.Label), Value: action.json})
	}
	menu.ActionID = actionID(name, kind, strings.Join(values, "\n"))

	return menu
}

// A UsersSelect is a menu of the workspace's users. Picking one runs the
// action, and [Interaction.SelectedUser] holds who was picked.
type UsersSelect struct {
	Placeholder string
	Action      Action
}

// A ConversationsSelect is a menu of the workspace's channels and
// conversations. Picking one runs the action, and
// [Interaction.SelectedConversation] holds which.
type ConversationsSelect struct {
	Placeholder string
	Action      Action
}

func (s UsersSelect) element() any {
	return picker("users_select", s.Placeholder, s.Action)
}

func (s ConversationsSelect) element() any {
	return picker("conversations_select", s.Placeholder, s.Action)
}

// picker is a menu of the workspace's users or conversations in Slack's
// JSON. It has no value of its own, so its action ID holds the action.
func picker(kind, placeholder string, action Action) any {
	return struct {
		Type        string `json:"type"`
		ActionID    string `json:"action_id"`
		Placeholder *text  `json:"placeholder"`
	}{kind, pickerID(action), plain(placeholder)}
}

func pickerID(action Action) string {
	encoded := encode(action)

	return encoded.name + "#" + encoded.json
}

// A Confirm is the dialog a [Button] shows before its click counts. Empty
// fields read "Are you sure?", "Confirm", and "Cancel".
//
//	&slack.Confirm{Text: "Refund $1,200 to Taylor?", Confirm: "Refund", Deny: "Keep"}
type Confirm struct {
	Title   string
	Text    string
	Confirm string
	Deny    string
}

func (c *Confirm) labels() (title, confirm, deny string) {
	title, confirm, deny = c.Title, c.Confirm, c.Deny
	if title == "" {
		title = "Are you sure?"
	}
	if confirm == "" {
		confirm = "Confirm"
	}
	if deny == "" {
		deny = "Cancel"
	}

	return title, confirm, deny
}

func (c *Confirm) wire() any {
	if c == nil {
		return nil
	}
	title, confirm, deny := c.labels()

	return struct {
		Title   *text `json:"title"`
		Text    *text `json:"text"`
		Confirm *text `json:"confirm"`
		Deny    *text `json:"deny"`
	}{plain(title), plain(c.Text), plain(confirm), plain(deny)}
}
