package social

import (
	"context"
	"net/http"
)

// WithTransport returns a context in which requests to the providers go to
// transport.
func WithTransport(ctx context.Context, transport http.RoundTripper) context.Context {
	return context.WithValue(ctx, transportKey{}, transport)
}
