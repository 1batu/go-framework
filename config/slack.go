package config

import "time"

// Slack holds the Slack app's credentials: the bot token that notifications
// post with, and the secret that verifies clicks on buttons and menus.
type Slack struct {
	// BotToken posts messages to channel routes without a token of their
	// own, from SLACK_BOT_TOKEN, or SLACK_BOT_USER_OAUTH_TOKEN when
	// SLACK_BOT_TOKEN isn't set.
	BotToken string
	// SigningSecret verifies that Slack signed each interaction request,
	// from SLACK_SIGNING_SECRET.
	SigningSecret string
	// Timeout is how long one request to Slack may take. Zero means 10
	// seconds.
	Timeout time.Duration
}

func slackFromEnv(env *Env) Slack {
	token, ok := env.Lookup("SLACK_BOT_TOKEN")
	if !ok {
		token = env.String("SLACK_BOT_USER_OAUTH_TOKEN", "")
	}

	return Slack{
		BotToken:      token,
		SigningSecret: env.String("SLACK_SIGNING_SECRET", ""),
	}
}
