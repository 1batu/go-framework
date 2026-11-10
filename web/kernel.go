package web

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/urls"
	"github.com/laravel/go-framework/view"
	"github.com/laravel/go-framework/vite"
)

// A Kernel is the outermost layer of an application: an [http.Handler] that
// turns each standard request into a [Request], runs Handler, and writes the
// [Response] that comes back.
//
// Around the handler, it works out the visitor's address and scheme from
// trusted proxies, drops a trailing slash from the path, gives the request an
// ID, recovers panics, renders errors, and logs one line for the request.
//
// The laravel package builds the application's kernel. Build one yourself to
// test a handler or middleware on its own. The zero Kernel answers every
// request with a 404.
type Kernel struct {
	// Config is the application's configuration. Nil means the defaults.
	Config *config.Config
	// Handler answers requests: the global middleware around the router.
	Handler Handler
	// Errors customizes how errors are reported and rendered.
	Errors Errors
	// Logger receives the request log and reported errors. Nil means
	// [slog.Default].
	Logger *slog.Logger
	// Proxies are the proxies whose forwarded headers are believed.
	Proxies Proxies
	// Health is the path of the health check, such as /up, which answers
	// without running Handler. Empty means there is none.
	Health string
	// Routes finds a route by name, for URL generation.
	Routes func(name string) (urls.Route, bool)
	// Public is the directory of static files. A path that names one of its
	// directories keeps its trailing slash.
	Public string
	// Stop is closed when the server begins to shut down, which ends event
	// streams.
	Stop <-chan struct{}
	// Views holds the views that [View] renders. Nil means there are none.
	Views fs.FS
	// ViewFuncs are functions of the application's own that every view may
	// call, alongside Laravel's helpers.
	ViewFuncs template.FuncMap

	once         sync.Once
	appEncrypter *crypt.Encrypter
	encrypterErr error
	generator    *urls.Generator
	viewEngine   *view.Engine
	assets       *vite.Vite
}

func (k *Kernel) config() *config.Config {
	k.init()

	return k.Config
}

func (k *Kernel) encrypter() (*crypt.Encrypter, error) {
	k.init()

	return k.appEncrypter, k.encrypterErr
}

// URLs returns a generator for URLs rooted at the application's URL,
// APP_URL. A handler should use [Request.URLs], which roots them at the host
// the visitor used.
func (k *Kernel) URLs() *urls.Generator {
	k.init()

	return k.generator
}

func (k *Kernel) logger() *slog.Logger {
	if k.Logger != nil {
		return k.Logger
	}

	return slog.Default()
}

func (k *Kernel) init() {
	k.once.Do(func() {
		if k.Config == nil {
			k.Config = config.Default()
		}

		app := k.Config.App
		if app.Key == "" {
			k.encrypterErr = crypt.ErrMissingKey
		} else {
			k.appEncrypter, k.encrypterErr = crypt.New(app.Key, app.Cipher, app.PreviousKeys...)
		}

		k.generator = &urls.Generator{
			Root:         app.URL,
			Key:          app.Key,
			PreviousKeys: app.PreviousKeys,
			Ignore:       app.SignedURLIgnore,
			Lookup:       k.Routes,
		}

		k.assets = vite.New(cmp.Or(k.Public, "public"))
		k.assets.Cache = !app.Debug

		if k.Views != nil {
			funcs := viewHelpers()
			funcs["vite"] = k.viteTags
			funcs["viteReactRefresh"] = k.assets.ReactRefresh
			maps.Copy(funcs, k.ViewFuncs)
			k.viewEngine = &view.Engine{FS: k.Views, Funcs: funcs, Reload: app.Debug}
		}
	})
}

// ServeHTTP answers a standard request.
func (k *Kernel) ServeHTTP(w http.ResponseWriter, hr *http.Request) {
	started := time.Now()
	r := k.request(hr)
	status := http.StatusInternalServerError
	level := slog.LevelInfo

	defer func() {
		// Cleanup happens after the visitor has the response, so it stays
		// out of the duration.
		elapsed := time.Since(started)
		r.state.cancel()
		r.state.finish(w)

		k.logger().Log(r.Context(), level, fmt.Sprintf("%s %s %d", r.Method, r.URL.Path, status),
			"status", status,
			"duration_ms", float64(elapsed.Microseconds())/1000,
		)
	}()

	if capture, ok := hr.Context().Value(captureKey{}).(capture); ok {
		*capture.into = r
		r.state.plainCookies = capture.plainCookies
	}

	var res *Response
	switch {
	case k.isHealthCheck(r):
		res, level = HTML(healthy), slog.LevelDebug
	case k.Handler == nil:
		res = k.renderError(r, &Error{Status: http.StatusNotFound})
	default:
		res = k.Handler.Respond(r)
	}

	if len(res.flash) > 0 {
		k.logger().WarnContext(r.Context(), "data flashed with a response was dropped, since the route has no session; flash data needs the StartSession middleware")
	}
	if res.Header.Get(RequestIDHeader) == "" {
		res.Header.Set(RequestIDHeader, r.ID())
	}

	written := &statusWriter{ResponseWriter: w}
	res.write(written, r)
	status = cmp.Or(written.status, res.status())
}

// statusWriter records the status that was sent, which only the writer
// knows for a file, a range request, or a standard handler.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 && status >= 200 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}

	return w.ResponseWriter.Write(p)
}

// ReadFrom keeps the connection's fast path for sending a file.
func (w *statusWriter) ReadFrom(src io.Reader) (int64, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}

	return io.Copy(w.ResponseWriter, src)
}

// Flush supports handlers that ask the writer itself to flush.
func (w *statusWriter) Flush() {
	http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets [http.ResponseController] reach the connection, to hijack it
// or set its deadlines.
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (k *Kernel) isHealthCheck(r *Request) bool {
	return k.Health != "" && r.URL.Path == k.Health && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

const healthy = `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>Application up</title>
<style>html{min-height:100%;background:linear-gradient(oklch(84.5% 0.143 164.978),#fff)}</style></head><body></body></html>`

// request wraps a standard request in the state the pipeline shares.
func (k *Kernel) request(hr *http.Request) *Request {
	cfg := k.config()
	st := &state{
		kernel: k,
		id:     requestID(hr.Header),
		limits: Limits{
			Body:    2 << 20,
			Uploads: 16 << 20,
			Fields:  cfg.Server.MaxInputVars,
			Files:   cfg.Server.MaxFileUploads,
		},
	}

	ctx, cancel := context.WithCancel(hr.Context())
	st.cancel = cancel
	ctx = context.WithValue(ctx, requestIDKey{}, st.id)
	ctx = crypt.NewContext(ctx, k.appEncrypter, k.encrypterErr)

	hr = hr.WithContext(ctx)
	k.Proxies.apply(hr, st)
	k.trimTrailingSlashes(hr)

	if hr.Body != nil && hr.Body != http.NoBody {
		mediaType, _, _ := mime.ParseMediaType(hr.Header.Get("Content-Type"))
		hr.Body = &limitedBody{body: hr.Body, state: st, form: mediaType == "multipart/form-data"}
	}

	return &Request{Request: hr, state: st}
}

// trimTrailingSlashes routes /users/ as /users, so routing and everything
// after it sees the path without the slash. A directory of static files
// keeps its slash: the file server redirects /docs to /docs/ to serve its
// index.html, so trimming it would loop.
//
// The slashes are trimmed from the path as it was sent, so an encoded slash
// that ends a parameter, as in /users/a%2F, stays part of its value.
func (k *Kernel) trimTrailingSlashes(hr *http.Request) {
	escaped := hr.URL.EscapedPath()
	if len(escaped) <= 1 || !strings.HasSuffix(escaped, "/") {
		return
	}

	path := hr.URL.Path
	if k.Public != "" && !strings.Contains(path, "..") {
		if info, err := os.Stat(filepath.Join(k.Public, filepath.FromSlash(path))); err == nil && info.IsDir() {
			return
		}
	}

	trimmed := *hr.URL
	trimmed.RawPath = trimSlashes(escaped)
	trimmed.Path, _ = url.PathUnescape(trimmed.RawPath)
	hr.URL = &trimmed
}

func trimSlashes(path string) string {
	if trimmed := strings.TrimRight(path, "/"); trimmed != "" {
		return trimmed
	}

	return "/"
}

// RequestIDHeader is the header a request's ID arrives in, and is returned
// in.
const RequestIDHeader = "X-Request-Id"

type requestIDKey struct{}

// RequestID returns the ID of the request that ctx belongs to, or "".
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)

	return id
}

// requestID keeps the ID a load balancer gave the request, so one ID follows
// it through every service, and makes a new one otherwise.
func requestID(header http.Header) string {
	if id := header.Get(RequestIDHeader); isReasonableID(id) {
		return id
	}

	var id [16]byte
	rand.Read(id[:])

	return hex.EncodeToString(id[:])
}

// isReasonableID reports whether a client's ID is safe to log. An ID with
// spaces or line breaks could forge a log line.
func isReasonableID(id string) bool {
	if len(id) < 1 || len(id) > 128 {
		return false
	}
	for _, char := range []byte(id) {
		if !isAlphanumeric(char) && !strings.ContainsRune("-_.:", rune(char)) {
			return false
		}
	}

	return true
}

// Proxies are the proxies an application trusts to report the visitor's
// address, scheme, and host in the X-Forwarded-* headers. The zero value
// trusts none, so those headers are removed from every request.
type Proxies struct {
	all      bool
	networks []netip.Prefix
}

// ParseProxies returns the proxies at the given addresses and networks,
// such as 10.0.0.0/8. A * trusts every proxy, which suits an application
// that only a load balancer can reach.
func ParseProxies(proxies ...string) (Proxies, error) {
	var trusted Proxies
	for _, proxy := range proxies {
		proxy = strings.TrimSpace(proxy)
		if proxy == "*" {
			return Proxies{all: true}, nil
		}

		network, err := netip.ParsePrefix(proxy)
		if err != nil {
			address, addressErr := netip.ParseAddr(proxy)
			if addressErr != nil {
				return Proxies{}, fmt.Errorf("web: %q isn't an IP address or network, such as 10.0.0.0/8", proxy)
			}
			network = netip.PrefixFrom(address, address.BitLen())
		}
		trusted.networks = append(trusted.networks, network.Masked())
	}

	return trusted, nil
}

func (p Proxies) trusts(address netip.Addr) bool {
	if p.all {
		return true
	}
	for _, network := range p.networks {
		if network.Contains(address) {
			return true
		}
	}

	return false
}

var forwardedHeaders = []string{
	"Forwarded",
	"X-Forwarded-For",
	"X-Forwarded-Host",
	"X-Forwarded-Port",
	"X-Forwarded-Prefix",
	"X-Forwarded-Proto",
}

// apply works out the visitor's address, scheme, and host. Forwarded headers
// from a peer that isn't a trusted proxy are removed, so nothing later can
// believe them by mistake.
func (p Proxies) apply(hr *http.Request, st *state) {
	peer, isAddress := peerAddress(hr.RemoteAddr)
	st.ip = hr.RemoteAddr
	if isAddress {
		st.ip = peer.String()
	}
	st.secure = hr.TLS != nil

	if !isAddress || !p.trusts(peer) {
		for _, name := range forwardedHeaders {
			hr.Header.Del(name)
		}
	} else {
		if client, ok := p.client(hr.Header.Values("X-Forwarded-For")); ok {
			st.ip = client.String()
		}
		if scheme := firstForwarded(hr.Header, "X-Forwarded-Proto"); strings.EqualFold(scheme, "http") || strings.EqualFold(scheme, "https") {
			st.secure = strings.EqualFold(scheme, "https")
		}
		if host := firstForwarded(hr.Header, "X-Forwarded-Host"); isValidHost(host) {
			hr.Host = host
		}
	}

	// A host such as example.com:@evil.com would pass for example.com in a
	// host check while every URL built from it pointed at evil.com.
	if !isValidHost(hr.Host) {
		hr.Host = "localhost"
	}
}

// client returns the visitor's address from the X-Forwarded-For chain: the
// last address that isn't a trusted proxy, or the first when all are.
func (p Proxies) client(values []string) (netip.Addr, bool) {
	var chain []netip.Addr
	for _, value := range values {
		for entry := range strings.SplitSeq(value, ",") {
			if address, ok := peerAddress(strings.TrimSpace(entry)); ok {
				chain = append(chain, address)
			}
		}
	}
	if len(chain) == 0 {
		return netip.Addr{}, false
	}

	for i := len(chain) - 1; i >= 0; i-- {
		if !p.trusts(chain[i]) {
			return chain[i], true
		}
	}

	return chain[0], true
}

// peerAddress parses an address that may carry a port or brackets.
func peerAddress(text string) (netip.Addr, bool) {
	if address, err := netip.ParseAddr(text); err == nil {
		return address.Unmap(), true
	}
	if address, err := netip.ParseAddrPort(text); err == nil {
		return address.Addr().Unmap(), true
	}
	if host, _, err := net.SplitHostPort(text); err == nil {
		text = host
	}
	address, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(text, "["), "]"))

	return address.Unmap(), err == nil
}

// firstForwarded returns a forwarded header's first value. Behind a chain
// of proxies each hop adds one, and the first is what the visitor used.
func firstForwarded(header http.Header, name string) string {
	first, _, _ := strings.Cut(header.Get(name), ",")

	return strings.TrimSpace(first)
}

func isValidHost(value string) bool {
	if value == "" {
		return false
	}

	host, port := value, ""
	if rest, bracketed := strings.CutPrefix(value, "["); bracketed {
		address, after, closed := strings.Cut(rest, "]")
		if _, err := netip.ParseAddr(address); err != nil || !closed {
			return false
		}
		host, port = "", after
	} else if colon := strings.LastIndexByte(value, ':'); colon >= 0 {
		host, port = value[:colon], value[colon:]
		if host == "" {
			return false
		}
	}

	for _, char := range []byte(host) {
		if !isAlphanumeric(char) && !strings.ContainsRune("-._", rune(char)) {
			return false
		}
	}
	if port == "" {
		return true
	}

	digits := strings.TrimPrefix(port, ":")
	if !strings.HasPrefix(port, ":") || len(digits) < 1 || len(digits) > 5 {
		return false
	}
	for _, char := range []byte(digits) {
		if char < '0' || char > '9' {
			return false
		}
	}

	return true
}

// Hostname returns the request's host without its port, such as example.com.
func (r *Request) Hostname() string {
	if u, err := url.Parse("//" + r.Host); err == nil {
		return u.Hostname()
	}

	return r.Host
}

// Report reports an error without failing the request: it is logged and
// passed to the application's report hook, as a returned server error is.
func (r *Request) Report(err error) {
	r.state.kernel.report(r, err)
}

type captureKey struct{}

type capture struct {
	into         **Request
	plainCookies []string
}

// Capture returns a copy of hr that makes the kernel leave the [Request] it
// builds in *into, so a test can inspect the session and route once the
// response is back. The cookies named in plainCookies reach handlers as they
// were sent, though they aren't encrypted. The webtest package uses it.
func Capture(hr *http.Request, into **Request, plainCookies ...string) *http.Request {
	return hr.WithContext(context.WithValue(hr.Context(), captureKey{}, capture{into, plainCookies}))
}
