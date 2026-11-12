package laravel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/mail/resend"
	"github.com/laravel/go-framework/mail/ses"
	"github.com/laravel/go-framework/mail/smtp"
	"github.com/laravel/go-framework/queue"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/storage"
	"github.com/laravel/go-framework/urls"
)

// newMailer returns the application's mailer, with Laravel's mailers and
// those of its packages, and its own. Options.Mail replaces every one of them.
func newMailer(cfg *config.Config, logger *slog.Logger, router *routing.Router, disks *storage.Disk, app *App, packages map[string]mail.Transport, options Options) (*mail.Mailer, error) {
	transports := map[string]mail.Transport{
		"log":    mail.LogTransport{Logger: logger},
		"resend": &resend.Transport{Key: cfg.Mail.Resend.Key},
		"ses":    ses.New(cfg.Mail.SES),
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
		// Disk panics for a name that isn't a disk, which an attachment's
		// disk name may be.
		Disks: func(name string) (fs.FS, error) {
			if _, ok := cfg.Filesystems.Disks[name]; !ok || disks == nil {
				return nil, fmt.Errorf("there's no disk named %s in config.Filesystems.Disks", name)
			}
			return disks.Disk(name), nil
		},
		Queue:  app.queueEmail,
		Logger: logger,
	})
}

// queueEmail dispatches a job that sends the email, encrypted with the
// application key.
func (a *App) queueEmail(ctx context.Context, email mail.QueuedEmail, encoded []byte) error {
	encrypter, err := a.kernel.Encrypter()
	if err != nil {
		return err
	}
	encrypted, err := encrypter.EncryptString(string(encoded))
	if err != nil {
		return err
	}
	q := a.Queue().Delay(email.Delay)
	if email.Connection != "" {
		q = q.Connection(email.Connection)
	}
	if email.Queue != "" {
		q = q.OnQueue(email.Queue)
	}
	_, err = q.Dispatch(ctx, deliverMail{Mailer: email.Mailer, Mailable: email.MailableName, Email: encrypted})

	return err
}

// deliverMail is the job that sends a queued email through a mailer.
// Mailable names the mailable's type in the clear, so a failed job shows
// which email it was, while the email itself stays encrypted.
type deliverMail struct {
	Mailer   string `json:"mailer"`
	Mailable string `json:"mailable,omitzero"`
	Email    string `json:"email"`
}

func (deliverMail) JobName() string { return "laravel.mail.deliver" }

func (deliverMail) JobOptions() queue.Options { return deliveryOptions }

func (j deliverMail) Handle(ctx context.Context, app *App) error {
	encrypter, err := app.kernel.Encrypter()
	if err != nil {
		return err
	}
	decrypted, err := encrypter.DecryptString(j.Email)
	if err != nil {
		return queue.Fail(err)
	}
	var email mail.Email
	if err := json.Unmarshal([]byte(decrypted), &email); err != nil {
		return queue.Fail(err)
	}

	return settle(app.Mailer().Use(j.Mailer).SendEmail(ctx, &email))
}

// settle ends a delivery job: a provider's error whose Permanent method
// reports true fails the job without another try, since sending again
// can't succeed, and other errors retry.
func settle(err error) error {
	if permanent, ok := errors.AsType[interface {
		error
		Permanent() bool
	}](err); ok && permanent.Permanent() {
		return queue.Fail(err)
	}

	return err
}

// deliveryOptions are the options of a job that delivers a message to a
// provider.
var deliveryOptions = queue.Options{Tries: 3, Backoff: []time.Duration{10 * time.Second, time.Minute}}
