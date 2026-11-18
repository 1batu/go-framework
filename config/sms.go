package config

import (
	"strings"
	"time"
)

// SMS holds the text message settings: the default sender, the number
// messages come from, and the Telnyx senders' credentials.
type SMS struct {
	// Sender names the sender that messages go through unless a send names
	// another, from SMS_SENDER: log, telnyx, or one of Senders. The default
	// is log, which sends nothing.
	Sender string
	// From is the number, short code, or sender ID that messages come from
	// unless the sender or the message names its own, from SMS_FROM.
	From string
	// QueueConnection and Queue are where queued messages go, from
	// SMS_QUEUE_CONNECTION and SMS_QUEUE. Empty means the queue's default
	// connection, and that connection's default queue.
	QueueConnection string
	Queue           string
	// Telnyx holds the telnyx sender's settings.
	Telnyx Telnyx
	// Senders are more Telnyx senders, by name, such as a second account
	// for on-call alerts. FromEnv leaves it empty, so the application sets
	// it:
	//
	//	cfg.SMS.Senders = map[string]config.Telnyx{
	//		"alerts": {Key: env.String("TELNYX_ALERTS_KEY", ""), From: "+15555550150"},
	//	}
	Senders map[string]Telnyx
}

// Telnyx holds the settings of a sender that sends through Telnyx's
// messaging API. Telnyx needs a number to send from, a messaging profile,
// or both.
type Telnyx struct {
	// Key is the API key, from TELNYX_KEY, or TELNYX_API_KEY when
	// TELNYX_KEY isn't set.
	Key string
	// MessagingProfileID is the messaging profile that sends each message,
	// from TELNYX_MESSAGING_PROFILE_ID. With only a profile, Telnyx picks a
	// number from the profile's number pool.
	MessagingProfileID string
	// From is the number, short code, or sender ID that this sender's
	// messages come from, in place of [SMS.From]. A message's own number
	// still wins.
	From string
	// Endpoint is Telnyx's API. Empty means https://api.telnyx.com.
	Endpoint string
	// Timeout is how long one request may take. Zero means 10 seconds.
	Timeout time.Duration
}

func smsFromEnv(env *Env) SMS {
	key, ok := env.Lookup("TELNYX_KEY")
	if !ok {
		key = env.String("TELNYX_API_KEY", "")
	}

	return SMS{
		Sender:          strings.ToLower(env.String("SMS_SENDER", "log")),
		From:            env.String("SMS_FROM", ""),
		QueueConnection: env.String("SMS_QUEUE_CONNECTION", ""),
		Queue:           env.String("SMS_QUEUE", ""),
		Telnyx: Telnyx{
			Key:                key,
			MessagingProfileID: env.String("TELNYX_MESSAGING_PROFILE_ID", ""),
		},
	}
}
