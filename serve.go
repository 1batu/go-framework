package laravel

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/laravel/go-framework/web"
)

// serve answers requests at addr until ctx is done or the process gets
// SIGINT or SIGTERM. It then stops accepting connections and gives the
// requests in progress the shutdown timeout to finish. A request still
// running at that deadline gets a 503 if its route has a timeout.
func (a *App) serve(ctx context.Context, addr string, stderr io.Writer) error {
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
		ErrorLog:          slog.NewLogLogger(a.logger.Handler(), slog.LevelWarn),
	}

	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()

	fmt.Fprintf(stderr, "Server running at `http://%s`. Press Ctrl+C to stop.\n", listener.Addr())

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}

	// A second Ctrl+C ends the process at once.
	release()

	timeout := a.Config().Server.ShutdownTimeout
	fmt.Fprintf(stderr, "Stopping. Waiting up to %s for requests in progress.\n", timeout)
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

		return fmt.Errorf("laravel: requests were still in progress after %s and were cut off", timeout)
	}

	return nil
}
