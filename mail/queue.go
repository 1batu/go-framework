package mail

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/laravel/go-framework/db"
)

// A QueuedEmail is a rendered email on its way to the queue, and where it
// goes.
type QueuedEmail struct {
	*Email
	// Mailer names the mailer that sends the email once a worker takes it.
	Mailer string
	// Connection and Queue are where the delivery job goes. Empty means
	// the queue's default connection, and that connection's default queue.
	Connection string
	Queue      string
	// Delay is how long the email waits before a worker may send it.
	Delay time.Duration
}

// QueueFunc pushes a queued email to the queue, as [Options.Queue].
// encoded is the email as JSON, which the job stores.
type QueueFunc func(ctx context.Context, email QueuedEmail, encoded []byte) error

// A QueueRecorder is a transport that records queued email in place of
// queueing it, as mailtest's fake does. Inside a transaction, the mailer
// records the email once the transaction commits, as it would queue it.
type QueueRecorder interface {
	RecordQueued(ctx context.Context, email QueuedEmail) error
}

// OnConnection returns a mailer whose [Mailer.Queue] pushes to the queue
// connection named name, in place of MAIL_QUEUE_CONNECTION.
func (m *Mailer) OnConnection(name string) *Mailer {
	c := m.clone()
	c.placement.connection = name

	return c
}

// OnQueue returns a mailer whose [Mailer.Queue] pushes to the queue named
// name, in place of MAIL_QUEUE.
func (m *Mailer) OnQueue(name string) *Mailer {
	c := m.clone()
	c.placement.queue = name

	return c
}

// Delay returns a mailer whose [Mailer.Queue] holds email for d before a
// worker may send it. Send doesn't wait.
func (m *Mailer) Delay(d time.Duration) *Mailer {
	c := m.clone()
	c.placement.delay = d

	return c
}

// Queue renders the mailable now and queues the email, so a worker sends
// it through m's mailer:
//
//	err := mail.To(customer).Queue(r, mails.OrderShipped{Order: order})
//
// The job holds the rendered email encrypted with the application key. It
// tries three times, ten seconds and then a minute apart, and fails
// without another try when the provider rejects the email for good: an
// error whose Permanent method reports true, such as a [RejectedError] for
// an HTTP provider's 4xx answer, or an SMTP server's 5xx reply.
//
// Queue fails when the view fails to render, the email has no recipients,
// an attachment can't be stored, such as one from AttachFS, or the job
// can't be pushed.
func (m *Mailer) Queue(ctx context.Context, mailable Mailable) error {
	m = m.bind(ctx, "mail.Mailer.Queue")
	email, err := m.Render(ctx, mailable)
	if err != nil {
		return err
	}

	return m.QueueEmail(ctx, email)
}

// QueueEmail queues an email that [Mailer.Render] returned, as
// [Mailer.Queue] does, such as a notification's email.
func (m *Mailer) QueueEmail(ctx context.Context, email *Email) error {
	m = m.bind(ctx, "mail.Mailer.QueueEmail")
	if len(email.To)+len(email.CC)+len(email.BCC) == 0 {
		return errors.New("mail: the email has no recipients: add them with To, or in the message")
	}
	encoded, err := json.Marshal(email)
	if err != nil {
		return fmt.Errorf("mail: the email can't be queued: %w", err)
	}
	queued := QueuedEmail{
		Email:      email,
		Mailer:     m.name,
		Connection: cmp.Or(m.placement.connection, m.app.config.Mail.QueueConnection),
		Queue:      cmp.Or(m.placement.queue, m.app.config.Mail.Queue),
		Delay:      m.placement.delay,
	}

	if recorder, ok := recorderOf(m.app.transports[m.name]); ok {
		return db.AfterCommit(ctx, func(ctx context.Context) error { return recorder.RecordQueued(ctx, queued) })
	}
	if m.app.queue == nil {
		return errors.New("mail: Queue needs Options.Queue, which laravel.New sets")
	}

	return m.app.queue(ctx, queued, encoded)
}

// recorderOf returns the transport's recorder, or that of the first
// mailer of a failover mailer that has one, as when a test sends every
// mailer through a fake.
func recorderOf(transport Transport) (QueueRecorder, bool) {
	if f, ok := transport.(failover); ok {
		for _, mailer := range f.mailers {
			if recorder, ok := recorderOf(mailer.transport); ok {
				return recorder, true
			}
		}

		return nil, false
	}
	recorder, ok := transport.(QueueRecorder)

	return recorder, ok
}

// A RejectedError is a provider's refusal of an email, with the HTTP
// status it answered.
type RejectedError struct {
	Status int
	Err    error
}

func (e *RejectedError) Error() string {
	return e.Err.Error()
}

func (e *RejectedError) Unwrap() error {
	return e.Err
}

// Permanent reports whether sending again can't succeed: a 4xx status
// other than 408, 409, and 429. A queued email fails without another try.
func (e *RejectedError) Permanent() bool {
	return e.Status >= 400 && e.Status < 500 && e.Status != 408 && e.Status != 409 && e.Status != 429
}

type placement struct {
	connection, queue string
	delay             time.Duration
}
