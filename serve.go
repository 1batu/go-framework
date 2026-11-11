package laravel

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/internal/console"
	"github.com/laravel/go-framework/web"
)

// Serve answers requests at addr, such as ":8080", as the serve command
// does, for a main of your own that runs the application alongside other
// work:
//
//	app, err := laravel.New(bootstrap.Options())
//	if err != nil {
//		log.Fatal(err)
//	}
//	defer app.Close()
//
//	if err := app.Serve(ctx, ":8080"); err != nil {
//		log.Fatal(err)
//	}
//
// It stops when ctx is done or the process is told to stop, and lets the
// requests in progress finish first, as the serve command does. Unlike
// [App.Run], it doesn't set the default logger or put the .env file's
// variables in the process's environment.
func (a *App) Serve(ctx context.Context, addr string) error {
	return a.serve(ctx, addr, console.New(os.Stdout, os.Stderr))
}

// serve answers requests at addr until ctx is done or the process gets
// SIGINT or SIGTERM. It then stops accepting connections and gives the
// requests in progress the shutdown timeout to finish. A request still
// running at that deadline has its context canceled with [web.ErrShutdown],
// and a handler that fails because of it answers with a 503.
//
// An APP_KEY that is set but isn't valid stops serve before it listens,
// since every encrypted cookie would fail. A missing key doesn't, so an
// application that encrypts nothing needs none.
func (a *App) serve(ctx context.Context, addr string, out *console.Output) error {
	if _, err := a.kernel.Encrypter(); err != nil && !errors.Is(err, crypt.ErrMissingKey) {
		return err
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	ctx, release := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer release()

	requests, cutOff := context.WithCancelCause(context.Background())
	defer cutOff(nil)

	// There is no read or write timeout for the whole request: uploads and
	// streams outlast any fixed one, and each route has its own timeout.
	server := &http.Server{
		Handler:           a,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		BaseContext:       func(net.Listener) context.Context { return requests },
		ErrorLog:          slog.NewLogLogger(a.kernel.Logger.Handler(), slog.LevelWarn),
	}

	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()

	out.Info(fmt.Sprintf("Server running at `http://%s`. Press Ctrl+C to stop.", listener.Addr()))

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}

	// A second Ctrl+C ends the process at once.
	release()

	timeout := a.Config().Server.ShutdownTimeout
	out.Info(fmt.Sprintf("Stopping. Waiting up to %s for requests in progress.", timeout))
	a.stop()

	deadline, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	if err := server.Shutdown(deadline); err != nil {
		cutOff(web.ErrShutdown)

		// The requests cut off get a moment to receive their 503.
		moment, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		server.Shutdown(moment)
		server.Close()

		out.Warn(fmt.Sprintf("Stopped with work still in progress after %s.", timeout))
	}

	return nil
}
