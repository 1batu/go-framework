package web

import (
	"context"
	"errors"

	"github.com/laravel/go-framework/db"
)

// Background runs work in a goroutine of its own, so the response doesn't
// wait for it, such as telling a webhook that an order shipped:
//
//	r.Background(func(ctx context.Context) error {
//		return webhooks.OrderShipped(ctx, order.ID)
//	})
//
// The work starts at once. Its context keeps the request's values, such as
// its ID for the log, but not its cancellation or its transaction, so the
// work carries on once the response has been sent. Read what the work needs from the request
// before you start it, since the request's body and uploads are gone once
// the handler returns.
//
// An error the work returns is reported as a handler's is, and a panic is
// recovered and reported. The server waits for the work when it shuts down,
// up to SERVER_SHUTDOWN_TIMEOUT, and work still running then has its
// context canceled with [ErrShutdown]. Nothing retries the work, and a
// crash loses it, so use a queued job for work that must happen.
func (r *Request) Background(work func(ctx context.Context) error) {
	run := func(ctx context.Context) {
		err := func() (err error) {
			defer func() {
				if value := recover(); value != nil {
					err = recovered(value)
				}
			}()

			return work(ctx)
		}()
		if err != nil && !(ctx.Err() != nil && errors.Is(context.Cause(ctx), ErrShutdown)) {
			r.Report(err)
		}
	}

	ctx := context.WithoutCancel(db.Outside(r.Context()))
	if start := r.state.kernel.Background; start != nil {
		start(ctx, run)
	} else {
		go run(ctx)
	}
}
