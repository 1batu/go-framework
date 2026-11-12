package notification

import (
	"context"

	"github.com/laravel/go-framework/mail"
)

const mailChannel = "mail"

// newMailChannel returns the channel that sends notification email through
// the notifier's mailer, so the mail fake records it like any other email.
func (n *Notifier) newMailChannel() Channel {
	return NewChannel(mailChannel, mail.Recipient.MailAddress, func(ctx context.Context, _ mail.Address, email *mail.Email) error {
		return n.mailer.SendEmail(ctx, email)
	})
}

// render builds the notifiable's email, addressed to it.
func (n *Notifier) render(ctx context.Context, mailable mail.Mailable, to mail.Address) (*mail.Email, error) {
	if n.mailer == nil {
		panic("notification: the notifier has no mailer: set Options.Mailer")
	}

	return n.mailer.To(to).Render(ctx, mailable)
}
