package laravel

import (
	"context"
	"errors"

	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/internal/scope"
	"github.com/laravel/go-framework/notification"
	"github.com/laravel/go-framework/queue"
)

// queueNotification dispatches a job that sends a message on a package
// channel, encrypted with the application key.
func (a *App) queueNotification(ctx context.Context, message notification.QueuedMessage) error {
	encrypter, err := a.kernel.Encrypter()
	if err != nil {
		return err
	}
	encrypted, err := encrypter.EncryptString(string(message.Data))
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
	_, err = q.Dispatch(ctx, deliverNotification{Channel: message.Channel, Message: encrypted})

	return err
}

// deliverNotification is the job that sends one notifiable's message on a
// package channel. Channel names the channel in the clear, so a failed job
// shows where it was going, while the route and message stay encrypted.
type deliverNotification struct {
	Channel string `json:"channel"`
	Message string `json:"message"`
}

func (deliverNotification) JobName() string { return "laravel.notification.deliver" }

func (deliverNotification) JobOptions() queue.Options { return deliveryOptions }

func (j deliverNotification) Handle(ctx context.Context) error {
	data, err := decryptDelivery(ctx, j.Message)
	if err != nil {
		return err
	}
	notifier := scope.Get[interface{ Notifier() *notification.Notifier }](ctx, "laravel.deliverNotification").Notifier()

	return settle(notifier.Deliver(ctx, j.Channel, []byte(data)))
}

// decryptDelivery decrypts a delivery job's payload with the application
// key. A payload that doesn't decrypt fails the job for good, since trying
// again can't help, and a missing key retries it.
func decryptDelivery(ctx context.Context, payload string) (string, error) {
	decrypted, err := crypt.DecryptString(ctx, payload)
	if errors.Is(err, crypt.ErrInvalidPayload) || errors.Is(err, crypt.ErrInvalidMAC) || errors.Is(err, crypt.ErrDecrypt) {
		return "", queue.Fail(err)
	}

	return decrypted, err
}
