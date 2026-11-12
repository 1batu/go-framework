package broadcast

import (
	"context"
	"net/http"
	"strings"
)

// SocketHeader is the request header that names the socket of the browser
// tab that sent it. Echo adds it to its requests, and Inertia's client adds
// it too once it has Echo.
const SocketHeader = "X-Socket-ID"

type requestSocketKey struct{}

type exceptKey struct{}

// WithRequestSocket returns a copy of ctx that knows the socket of the
// browser tab that sent the request, from its X-Socket-ID header, for
// [ToOthers]. The kernel calls it for every request that sends the header.
func WithRequestSocket(ctx context.Context, socket string) context.Context {
	return context.WithValue(ctx, requestSocketKey{}, socket)
}

// ToOthers returns a copy of ctx whose broadcasts leave out the browser tab
// that sent the request, named by its X-Socket-ID header. The user's other
// tabs still receive them:
//
//	err := r.Broadcast().Event(broadcast.ToOthers(r.Context()), events.OrderShipped{OrderID: 42})
//
// Without the header, nobody is left out. A header that isn't a socket ID
// fails the broadcast with a 400.
func ToOthers(ctx context.Context) context.Context {
	socket, _ := ctx.Value(requestSocketKey{}).(string)

	return ExceptSocket(ctx, socket)
}

// ExceptSocket returns a copy of ctx whose broadcasts leave out socket,
// such as 123.456, which works outside a request too. An ID without the
// form digits.digits fails the broadcast. "" leaves nobody out.
func ExceptSocket(ctx context.Context, socket string) context.Context {
	return context.WithValue(ctx, exceptKey{}, socket)
}

func exceptedSocket(ctx context.Context) (string, error) {
	socket, _ := ctx.Value(exceptKey{}).(string)
	if socket == "" {
		return "", nil
	}

	return socket, ValidateSocket(socket)
}

// ValidateSocket reports whether socket is a socket ID, digits.digits, as
// in 123.456. The error responds with a 400.
func ValidateSocket(socket string) error {
	left, right, found := strings.Cut(socket, ".")
	if !found || len(socket) > 200 || !isDigits(left) || !isDigits(right) {
		return statusError{http.StatusBadRequest, "A broadcast socket ID must have the form digits.digits."}
	}

	return nil
}

func isDigits(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
}
