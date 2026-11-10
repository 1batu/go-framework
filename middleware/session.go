package middleware

import (
	"encoding/json/v2"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/cookie"
	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/session"
	"github.com/laravel/go-framework/web"
)

// browserCookieLimit is the largest cookie browsers keep, in bytes.
const browserCookieLimit = 4096

// StartSession loads the visitor's session before the handler runs and
// saves it afterward, before any of the response is sent. The handler
// reads the session with r.Session().
type StartSession struct {
	// Store keeps the sessions' data. Nil keeps each session in its own
	// cookie, which needs the [EncryptCookies] middleware around this one.
	Store session.Store
}

func (m StartSession) Handle(r *web.Request, next web.Next) (*web.Response, error) {
	cfg := r.Config()
	name := cfg.Session.Cookie

	encrypter, err := m.encrypter(r)
	if err != nil {
		return nil, err
	}

	var sent string
	if c, err := r.Cookie(name); err == nil {
		sent = c.Value
	}

	s, err := m.load(r, sent, encrypter)
	if err != nil {
		return nil, err
	}
	r.SetSession(s)

	remember := r.Method == http.MethodGet && r.Route().URI != "" && !r.IsAJAX() && !r.IsPrefetch()
	url := r.FullURL()

	res := next(r)

	if remember {
		s.SetPreviousURL(url)
	}
	s.AgeFlash()

	value, err := m.save(r, s, encrypter)
	if err != nil {
		return nil, err
	}

	sessionCookie := &http.Cookie{Name: name, Value: value, HttpOnly: cfg.Session.HTTPOnly}
	if !cfg.Session.ExpireOnClose {
		sessionCookie.MaxAge = int(cfg.Session.Lifetime / time.Second)
	}

	return res.WithCookie(sessionCookie), nil
}

// encrypter returns the encrypter for the session's payload, or nil when
// the payload is stored as it is.
func (m StartSession) encrypter(r *web.Request) (*crypt.Encrypter, error) {
	cfg := r.Config().Session

	if m.Store != nil {
		if !cfg.Encrypt {
			return nil, nil
		}

		return r.Encrypter()
	}

	switch encrypts, runs := encryptsCookie(r, cfg.Cookie); {
	case !runs:
		return nil, web.Abortf(http.StatusInternalServerError, "middleware: the cookie session driver requires the EncryptCookies middleware")
	case !encrypts:
		return nil, web.Abortf(http.StatusInternalServerError, "middleware: the cookie session driver requires the %s cookie to be encrypted: remove it from EncryptCookies.Except", cfg.Cookie)
	}

	return r.Encrypter()
}

// cookiePayload is a whole session, as the cookie driver keeps it.
type cookiePayload struct {
	ID      string         `json:"id"`
	Data    map[string]any `json:"data"`
	Expires int64          `json:"expires"`
}

func (m StartSession) load(r *web.Request, sent string, encrypter *crypt.Encrypter) (*session.Session, error) {
	if m.Store == nil {
		var payload cookiePayload
		if json.Unmarshal([]byte(sent), &payload) != nil || payload.Expires <= time.Now().Unix() {
			return session.New("", nil), nil
		}

		return session.New(payload.ID, payload.Data), nil
	}

	if !session.ValidID(sent) {
		return session.New("", nil), nil
	}

	stored, err := m.Store.Read(r.Context(), sent)
	if err != nil {
		return nil, err
	}

	if collector, ok := m.Store.(session.GarbageCollector); ok && rand.IntN(50) == 0 {
		if err := collector.CollectGarbage(r.Context()); err != nil {
			r.Report(err)
		}
	}

	return session.New(sent, decode(stored, encrypter)), nil
}

// decode returns a stored session's data. A payload that can't be read,
// such as one encrypted with a key the application no longer has, is an
// empty session.
func decode(stored []byte, encrypter *crypt.Encrypter) map[string]any {
	if encrypter != nil {
		decrypted, err := encrypter.DecryptString(string(stored))
		if err != nil {
			return nil
		}

		stored = []byte(decrypted)
	}

	var data map[string]any
	if json.Unmarshal(stored, &data) != nil {
		return nil
	}

	return data
}

// save stores the session and returns the value of its cookie.
func (m StartSession) save(r *web.Request, s *session.Session, encrypter *crypt.Encrypter) (string, error) {
	cfg := r.Config()

	if m.Store == nil {
		payload, err := json.Marshal(cookiePayload{
			ID:      s.ID(),
			Data:    s.All(),
			Expires: time.Now().Add(cfg.Session.Lifetime).Unix(),
		})
		if err != nil {
			return "", err
		}

		return string(payload), ensureBrowsersKeep(r, cfg, string(payload), encrypter)
	}

	for _, id := range s.Destroyed() {
		if err := m.Store.Destroy(r.Context(), id); err != nil {
			return "", err
		}
	}

	payload, err := json.Marshal(s.All())
	if err != nil {
		return "", err
	}
	if encrypter != nil {
		encrypted, err := encrypter.EncryptString(string(payload))
		if err != nil {
			return "", err
		}

		payload = []byte(encrypted)
	}

	return s.ID(), m.Store.Write(r.Context(), s.ID(), payload)
}

// ensureBrowsersKeep fails when the session cookie is too large for a
// browser to keep, which would silently lose the session. In production
// the failure is only reported, so one large session doesn't take a page
// down.
func ensureBrowsersKeep(r *web.Request, cfg *config.Config, payload string, encrypter *crypt.Encrypter) error {
	name := cfg.Session.Cookie

	// EncryptCookies encrypts the value on the way out, so measure what it
	// will send.
	encrypted, err := cookie.Encrypt(encrypter, name, payload)
	if err != nil {
		return err
	}

	size := len(name) + len("=") + len(cookie.Escape(encrypted))
	if size <= browserCookieLimit {
		return nil
	}

	err = web.Abortf(http.StatusInternalServerError,
		"middleware: the encrypted session cookie is %d bytes, and browsers ignore cookies over %d bytes, so they won't keep this session: store less in it, or choose another session driver",
		size, browserCookieLimit)
	if cfg.App.Debug || cfg.App.Env == config.Testing {
		return err
	}
	r.Report(err)

	return nil
}
