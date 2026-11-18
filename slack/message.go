package slack

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/url"
	"strings"
)

// A Message is a Slack message: its text, the Block Kit blocks that lay it
// out, and options such as the thread it replies in.
//
//	slack.Message{
//		Text: "Invoice #42 was paid",
//		Blocks: []slack.Block{
//			slack.Header{Text: "Invoice paid"},
//			slack.Section{Text: slack.Markdownf("*%s* paid invoice *#42*.", customer.Name)},
//			slack.Divider{},
//			slack.Actions{Elements: []slack.Element{slack.Button{Label: "View invoice", URL: invoiceURL, Style: slack.Primary}}},
//		},
//	}
//
// Slack shows the text in notifications and reads it to screen readers in
// place of the blocks, so it should say what the blocks say. Plain text,
// such as headers and button labels, isn't read as markup.
//
// The message encodes to the JSON that Slack's API takes. Sending it
// checks it against Slack's limits, such as 50 blocks and 3,000 characters
// of section text, and fails with every problem it finds before it posts
// anything.
type Message struct {
	Text   Markdown
	Blocks []Block

	// Thread replies in the thread of the message with this timestamp,
	// its ts. ReplyBroadcast shows the reply in the channel too.
	Thread         string
	ReplyBroadcast bool
	// Username, IconEmoji, such as ":rocket:", and IconURL post under
	// another name or icon. They need the chat:write.customize scope, and
	// webhooks ignore them.
	Username  string
	IconEmoji string
	IconURL   string
	// HideLinkPreviews and HideMediaPreviews turn off Slack's previews of
	// the message's links and media.
	HideLinkPreviews  bool
	HideMediaPreviews bool
}

// wireMessage is a message in Slack's JSON.
type wireMessage struct {
	Text           string           `json:"text"`
	Blocks         []jsontext.Value `json:"blocks,omitzero"`
	ThreadTS       string           `json:"thread_ts,omitzero"`
	ReplyBroadcast bool             `json:"reply_broadcast,omitzero"`
	Username       string           `json:"username,omitzero"`
	IconEmoji      string           `json:"icon_emoji,omitzero"`
	IconURL        string           `json:"icon_url,omitzero"`
	UnfurlLinks    *bool            `json:"unfurl_links,omitzero"`
	UnfurlMedia    *bool            `json:"unfurl_media,omitzero"`
}

// MarshalJSON encodes the message as Slack's API takes it.
func (m Message) MarshalJSON() ([]byte, error) {
	w := wireMessage{
		Text:           string(m.Text),
		ThreadTS:       m.Thread,
		ReplyBroadcast: m.ReplyBroadcast,
		Username:       m.Username,
		IconEmoji:      m.IconEmoji,
		IconURL:        m.IconURL,
	}
	for _, block := range m.Blocks {
		data, err := json.Marshal(block.wire(), json.Deterministic(true))
		if err != nil {
			return nil, err
		}
		w.Blocks = append(w.Blocks, data)
	}
	off := false
	if m.HideLinkPreviews {
		w.UnfurlLinks = &off
	}
	if m.HideMediaPreviews {
		w.UnfurlMedia = &off
	}

	return json.Marshal(w)
}

// UnmarshalJSON decodes a message that MarshalJSON encoded, such as for a
// queued notification. Each block keeps the JSON it was encoded as.
func (m *Message) UnmarshalJSON(data []byte) error {
	var w wireMessage
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	*m = Message{
		Text:              Markdown(w.Text),
		Thread:            w.ThreadTS,
		ReplyBroadcast:    w.ReplyBroadcast,
		Username:          w.Username,
		IconEmoji:         w.IconEmoji,
		IconURL:           w.IconURL,
		HideLinkPreviews:  w.UnfurlLinks != nil && !*w.UnfurlLinks,
		HideMediaPreviews: w.UnfurlMedia != nil && !*w.UnfurlMedia,
	}
	for _, raw := range w.Blocks {
		m.Blocks = append(m.Blocks, decodedBlock(raw))
	}

	return nil
}

// BuilderURL returns a link to Slack's Block Kit Builder that previews the
// message's blocks, for while you design them.
func (m Message) BuilderURL() (string, error) {
	data, err := m.MarshalJSON()
	if err != nil {
		return "", err
	}
	var w wireMessage
	if err := json.Unmarshal(data, &w); err != nil {
		return "", err
	}
	preview, err := json.Marshal(struct {
		Blocks []jsontext.Value `json:"blocks"`
	}{w.Blocks})
	if err != nil {
		return "", err
	}

	return "https://app.slack.com/block-kit-builder#" + strings.ReplaceAll(url.QueryEscape(string(preview)), "+", "%20"), nil
}

// decodedBlock is a block read back from JSON, which posts as it was
// encoded.
type decodedBlock jsontext.Value

func (decodedBlock) kind() string { return "JSON" }

func (b decodedBlock) wire() any {
	return jsontext.Value(b)
}
