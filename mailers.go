package laravel

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/mail"
	"github.com/laravel/go-framework/mail/resend"
	"github.com/laravel/go-framework/mail/ses"
	"github.com/laravel/go-framework/mail/smtp"
	"github.com/laravel/go-framework/queue"
	"github.com/laravel/go-framework/storage"
)

// newMailer returns the application's mailer, with Laravel's mailers and
// those of its packages, and its own in Options.Mailers.
func newMailer(cfg *config.Config, logger *slog.Logger, disks *storage.Disk, app *App, packages map[string]mail.Transport, views mail.Views, options Options) (*mail.Mailer, error) {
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

	return mail.New(mail.Options{
		Config:      cfg,
		Transports:  transports,
		Views:       views,
		ViewContext: app.Context,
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
	q := a.kernel.Queue.Delay(email.Delay)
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

func (j deliverMail) Handle(ctx context.Context) error {
	decrypted, err := decryptDelivery(ctx, j.Email)
	if err != nil {
		return err
	}
	var email mail.Email
	if err := json.Unmarshal([]byte(decrypted), &email); err != nil {
		return queue.Fail(err)
	}

	return settle(mail.Use(j.Mailer).SendEmail(ctx, &email))
}

// settle ends a delivery job: a provider's error whose Permanent method
// reports true fails the job without another try, since sending again
// can't succeed, and other errors retry.
func settle(err error) error {
	if permanent(err) {
		return queue.Fail(err)
	}

	return err
}

// permanent reports whether err, or the error it wraps, has a Permanent
// method that reports true. Joined errors, such as the failover mailer's,
// are permanent only when each is, since one mailer that may still send
// the email is worth another try.
func permanent(err error) bool {
	switch err := err.(type) {
	case interface{ Permanent() bool }:
		return err.Permanent()
	case interface{ Unwrap() error }:
		return permanent(err.Unwrap())
	case interface{ Unwrap() []error }:
		errs := err.Unwrap()
		return len(errs) > 0 && !slices.ContainsFunc(errs, func(err error) bool { return !permanent(err) })
	}

	return false
}

// deliveryOptions are the options of a job that delivers a message to a
// provider.
var deliveryOptions = queue.Options{Tries: 3, Backoff: []time.Duration{10 * time.Second, time.Minute}}
