package laravel

import (
	"log/slog"
	"maps"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/mail/resend"
	"github.com/laravel/go-framework/mail/ses"
	"github.com/laravel/go-framework/mail/smtp"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/urls"
)

// newMailer returns the application's mailer, with Laravel's mailers and
// those of its packages, and its own. Options.Mail replaces every one of them.
func newMailer(cfg *config.Config, logger *slog.Logger, router *routing.Router, packages map[string]mail.Transport, options Options) (*mail.Mailer, error) {
	transports := map[string]mail.Transport{
		"log":    mail.LogTransport{Logger: logger},
		"resend": &resend.Transport{Key: cfg.Mail.Resend.Key},
		"ses": &ses.Transport{
			Region:           cfg.Mail.SES.Region,
			AccessKeyID:      cfg.Mail.SES.AccessKeyID,
			SecretAccessKey:  cfg.Mail.SES.SecretAccessKey,
			SessionToken:     cfg.Mail.SES.SessionToken,
			ConfigurationSet: cfg.Mail.SES.ConfigurationSet,
			Endpoint:         cfg.Mail.SES.Endpoint,
		},
		"smtp": &smtp.Transport{
			Scheme:      cfg.Mail.SMTP.Scheme,
			Host:        cfg.Mail.SMTP.Host,
			Port:        cfg.Mail.SMTP.Port,
			Username:    cfg.Mail.SMTP.Username,
			Password:    cfg.Mail.SMTP.Password,
			LocalDomain: cfg.Mail.SMTP.LocalDomain,
		},
	}
	maps.Copy(transports, packages)
	maps.Copy(transports, options.Mailers)
	if options.Mail != nil {
		for name := range transports {
			transports[name] = options.Mail
		}
	}

	return mail.New(mail.Options{
		Config:     cfg,
		Transports: transports,
		URLs: &urls.Generator{
			Root:         cfg.App.URL,
			Key:          cfg.App.Key,
			PreviousKeys: cfg.App.PreviousKeys,
			Ignore:       cfg.App.SignedURLIgnore,
			Lookup:       router.Lookup,
		},
		Logger: logger,
	})
}
