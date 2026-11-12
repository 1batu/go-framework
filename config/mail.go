package config

import "strings"

// Mail holds the mail settings: the default mailer, the sender, and each
// built-in mailer's credentials.
type Mail struct {
	// Mailer names the mailer that email goes through, from MAIL_MAILER:
	// log, resend, ses, smtp, failover, or one of Options.Mailers.
	Mailer string
	// FromAddress and FromName are the sender of every email whose message
	// names none, from MAIL_FROM_ADDRESS and MAIL_FROM_NAME. The name
	// defaults to APP_NAME.
	FromAddress string
	FromName    string
	// LogoURL is the image that the mail layout's header shows, from
	// MAIL_LOGO_URL. Empty shows APP_NAME instead.
	LogoURL string
	// Failover names the mailers that the failover mailer tries in order.
	// FromEnv leaves it empty, so the application sets it:
	//
	//	cfg.Mail.Failover = []string{"resend", "ses"}
	Failover []string
	// Resend holds the resend mailer's settings.
	Resend Resend
	// SES holds the ses mailer's settings.
	SES SES
	// SMTP holds the smtp mailer's settings.
	SMTP SMTP
	// QueueConnection and Queue are where queued email goes, from
	// MAIL_QUEUE_CONNECTION and MAIL_QUEUE. Empty means the queue's default
	// connection, and that connection's default queue.
	QueueConnection string
	Queue           string
}

// Resend holds the settings of the mailer that sends through Resend.
type Resend struct {
	// Key is the API key, from RESEND_KEY.
	Key string
}

// SES holds the settings of the mailer that sends through Amazon SES.
type SES struct {
	// Region is the AWS region, from AWS_DEFAULT_REGION. Empty means the region
	// the AWS SDKs find: AWS_REGION, the AWS profile's region, or the EC2
	// instance's region, and otherwise us-east-1.
	Region string
	// AccessKeyID, SecretAccessKey, and SessionToken are the credentials,
	// from AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY, and AWS_SESSION_TOKEN.
	// Without keys, the mailer finds credentials as the AWS SDKs do, such
	// as a server's IAM role.
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
	// ConfigurationSet is the configuration set every email sends with,
	// from SES_CONFIGURATION_SET.
	ConfigurationSet string
	// Endpoint replaces the regional endpoint, from AWS_ENDPOINT_URL_SESV2,
	// such as for a local SES emulator.
	Endpoint string
}

// SMTP holds the settings of the mailer that sends through an SMTP server.
type SMTP struct {
	// Scheme is smtp, which upgrades to TLS when the server offers it, or
	// smtps, which connects over TLS, from MAIL_SCHEME. Empty means smtps
	// on port 465 and smtp otherwise.
	Scheme string
	// Host and Port are the server's address, from MAIL_HOST and MAIL_PORT.
	Host string
	Port int
	// Username and Password sign in to the server, from MAIL_USERNAME and
	// MAIL_PASSWORD. Empty means the server needs no sign-in.
	Username string
	Password string
	// LocalDomain is the name the mailer greets the server with, from
	// MAIL_EHLO_DOMAIN. Empty means localhost.
	LocalDomain string
}

func mailFromEnv(env *Env, appName string) Mail {
	return Mail{
		Mailer:      strings.ToLower(env.String("MAIL_MAILER", "log")),
		FromAddress: env.String("MAIL_FROM_ADDRESS", "hello@example.com"),
		FromName:    env.String("MAIL_FROM_NAME", appName),
		LogoURL:     env.String("MAIL_LOGO_URL", ""),
		Resend:      Resend{Key: env.String("RESEND_KEY", "")},
		SES: SES{
			Region:           env.String("AWS_DEFAULT_REGION", ""),
			AccessKeyID:      env.String("AWS_ACCESS_KEY_ID", ""),
			SecretAccessKey:  env.String("AWS_SECRET_ACCESS_KEY", ""),
			SessionToken:     env.String("AWS_SESSION_TOKEN", ""),
			ConfigurationSet: env.String("SES_CONFIGURATION_SET", ""),
			Endpoint:         env.String("AWS_ENDPOINT_URL_SESV2", ""),
		},
		SMTP: SMTP{
			Scheme:      strings.ToLower(env.String("MAIL_SCHEME", "")),
			Host:        env.String("MAIL_HOST", "127.0.0.1"),
			Port:        Value(env, "MAIL_PORT", 2525, parsePort),
			Username:    env.String("MAIL_USERNAME", ""),
			Password:    env.String("MAIL_PASSWORD", ""),
			LocalDomain: env.String("MAIL_EHLO_DOMAIN", ""),
		},
		QueueConnection: env.String("MAIL_QUEUE_CONNECTION", ""),
		Queue:           env.String("MAIL_QUEUE", ""),
	}
}
