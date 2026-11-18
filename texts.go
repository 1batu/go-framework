package laravel

import (
	"context"
	"log/slog"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/internal/scope"
	"github.com/laravel/go-framework/queue"
	"github.com/laravel/go-framework/sms"
)

// newTexter returns the application's texter, with Laravel's senders and
// those that config.SMS.Senders adds. Options.SMS replaces every one of
// them.
func newTexter(cfg *config.Config, logger *slog.Logger, app *App, options Options) (*sms.Texter, error) {
	return sms.New(sms.Options{Config: cfg.SMS, Sender: options.SMS, Queue: app.queueSMS, Logger: logger})
}

// queueSMS dispatches a job that sends the message, encrypted with the
// application key.
func (a *App) queueSMS(ctx context.Context, message sms.QueuedMessage, encoded []byte) error {
	encrypter, err := a.kernel.Encrypter()
	if err != nil {
		return err
	}
	encrypted, err := encrypter.EncryptString(string(encoded))
	if err != nil {
		return err
	}
	q := a.kernel.Queue.Delay(message.Delay)
	if message.Connection != "" {
		q = q.Connection(message.Connection)
	}
	if message.Queue != "" {
		q = q.OnQueue(message.Queue)
	}
	_, err = q.Dispatch(ctx, deliverSMS{Sender: message.Sender, Message: encrypted})

	return err
}

// deliverSMS is the job that sends a queued text message through a
// sender. Sender names the sender in the clear, so a failed job shows
// where it was going, while the message stays encrypted.
type deliverSMS struct {
	Sender  string `json:"sender"`
	Message string `json:"message"`
}

func (deliverSMS) JobName() string { return "laravel.sms.deliver" }

func (deliverSMS) JobOptions() queue.Options { return deliveryOptions }

func (j deliverSMS) Handle(ctx context.Context) error {
	decrypted, err := decryptDelivery(ctx, j.Message)
	if err != nil {
		return err
	}
	texter := scope.Get[interface{ SMS() *sms.Texter }](ctx, "laravel.deliverSMS").SMS()

	return settle(texter.Deliver(ctx, j.Sender, []byte(decrypted)))
}
