// Package session keeps data for one visitor across requests.
//
// The StartSession middleware loads a [Session] before the handler runs and
// saves it afterward. A handler reads it from the request:
//
//	r.Session().Put("locale", "fr")
//	locale, _ := session.Value[string](r.Session(), "locale")
//
// Session data is stored as JSON, so a value read on a later request has its
// JSON type: a number is a float64 and a struct is a map. [Value] converts it
// back to the type you ask for.
package session

import (
	"cmp"
	"crypto/rand"
	"encoding/json/v2"
	"slices"
	"sync"

	"github.com/laravel/go-framework/internal/dot"
)

const (
	idLength    = 40
	tokenKey    = "_token"
	flashNew    = "_flash.new"
	flashOld    = "_flash.old"
	oldInputKey = "_old_input"
	errorsKey   = "errors"
	previousURL = "_previous.url"
	alphabet    = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
)

// A Session is one visitor's data. Keys are dot paths, so "cart.items" reads
// the items key of the cart map. A Session is safe for concurrent use.
type Session struct {
	mu        sync.Mutex
	id        string
	data      map[string]any
	destroyed []string
}

// New returns the session with the given ID and data. An ID that [NewID]
// couldn't have made is replaced, so a visitor can't choose their own.
func New(id string, data map[string]any) *Session {
	if !ValidID(id) {
		id = NewID()
	}
	if data == nil {
		data = map[string]any{}
	}

	s := &Session{id: id, data: data}
	if s.Token() == "" {
		s.RegenerateToken()
	}

	return s
}

// NewID returns a random session ID.
func NewID() string {
	return random(idLength)
}

// ValidID reports whether id has the form of a session ID.
func ValidID(id string) bool {
	if len(id) != idLength {
		return false
	}
	for _, c := range []byte(id) {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9') {
			return false
		}
	}

	return true
}

func random(length int) string {
	text := make([]byte, 0, length)
	buffer := make([]byte, length)
	for len(text) < length {
		rand.Read(buffer)
		for _, b := range buffer {
			// Bytes at or above 248 would favor the start of the alphabet.
			if b < 248 && len(text) < length {
				text = append(text, alphabet[int(b)%len(alphabet)])
			}
		}
	}

	return string(text)
}

// ID returns the session's ID.
func (s *Session) ID() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.id
}

// Get returns the value at key, or nil when there is none.
func (s *Session) Get(key string) any {
	s.mu.Lock()
	defer s.mu.Unlock()

	value, _ := dot.Get(s.data, key)

	return value
}

// Value returns the session's value at key as a T. It reports false when the
// key is missing or its value isn't a T.
func Value[T any](s *Session, key string) (T, bool) {
	var zero T

	value := s.Get(key)
	if value == nil {
		return zero, false
	}
	if typed, ok := value.(T); ok {
		return typed, true
	}

	// A value loaded from storage has its JSON type, so decode it into T.
	encoded, err := json.Marshal(value)
	if err != nil {
		return zero, false
	}
	var typed T
	if err := json.Unmarshal(encoded, &typed); err != nil {
		return zero, false
	}

	return typed, true
}

// Has reports whether key holds a value other than nil.
func (s *Session) Has(key string) bool {
	return s.Get(key) != nil
}

// Exists reports whether key is present, even when its value is nil.
func (s *Session) Exists(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, ok := dot.Get(s.data, key)

	return ok
}

// Put stores value at key.
func (s *Session) Put(key string, value any) {
	s.mu.Lock()
	defer s.mu.Unlock()

	dot.Set(s.data, key, value)
}

// Pull returns the value at key and removes it.
func (s *Session) Pull(key string) any {
	s.mu.Lock()
	defer s.mu.Unlock()

	value, _ := dot.Get(s.data, key)
	dot.Forget(s.data, key)

	return value
}

// Forget removes the given keys.
func (s *Session) Forget(keys ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, key := range keys {
		dot.Forget(s.data, key)
	}
}

// Flush removes everything from the session except its CSRF token, so the
// visitor's open forms still submit.
func (s *Session) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()

	token, ok := s.data[tokenKey]
	s.data = map[string]any{}
	if ok {
		s.data[tokenKey] = token
	}
}

// All returns a copy of the session's data.
func (s *Session) All() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()

	return dot.Clone(s.data)
}

// Flash stores value at key for the next request only.
func (s *Session) Flash(key string, value any) {
	s.mu.Lock()
	defer s.mu.Unlock()

	dot.Set(s.data, key, value)
	s.setKeys(flashNew, appendUnique(s.keys(flashNew), key))
	s.setKeys(flashOld, without(s.keys(flashOld), key))
}

// Now stores value at key for the current request only.
func (s *Session) Now(key string, value any) {
	s.mu.Lock()
	defer s.mu.Unlock()

	dot.Set(s.data, key, value)
	s.setKeys(flashOld, appendUnique(s.keys(flashOld), key))
}

// Reflash keeps all flash data for one more request.
func (s *Session) Reflash() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.setKeys(flashNew, appendUnique(s.keys(flashNew), s.keys(flashOld)...))
	s.setKeys(flashOld, nil)
}

// Keep keeps the given flash keys for one more request.
func (s *Session) Keep(keys ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.setKeys(flashNew, appendUnique(s.keys(flashNew), keys...))
	s.setKeys(flashOld, without(s.keys(flashOld), keys...))
}

// AgeFlash removes the flash data the previous request left and marks this
// request's flash data as the next to go. StartSession calls it before it
// saves the session.
func (s *Session) AgeFlash() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, key := range s.keys(flashOld) {
		dot.Forget(s.data, key)
	}
	s.setKeys(flashOld, s.keys(flashNew))
	s.setKeys(flashNew, nil)
}

// passwordFields are left out of old input, so a password is never written
// to the session's store or sent back in a form.
var passwordFields = []string{"password", "password_confirmation", "current_password"}

// FlashInput flashes input, so the next request can show a form with what
// the visitor typed. Password fields are left out.
func (s *Session) FlashInput(input map[string]any) {
	kept := make(map[string]any, len(input))
	for key, value := range input {
		if !slices.Contains(passwordFields, key) {
			kept[key] = value
		}
	}

	s.Flash(oldInputKey, kept)
}

// OldInput returns the value at key in the input the previous request
// flashed, or nil.
func (s *Session) OldInput(key string) any {
	return s.Get(oldInputKey + "." + key)
}

// DefaultBag is the error bag of a form that doesn't name one.
const DefaultBag = "default"

// FlashErrors flashes a form's errors, by field, so the next request can show
// them. The bag names the form on a page with several, and "" is
// [DefaultBag]. Other bags flashed by the same request are kept.
func (s *Session) FlashErrors(bag string, fields map[string][]string) {
	// The bags are kept in the shape a stored session reads back, so a dot
	// path such as errors.default.email finds the same value before and
	// after the session is saved.
	bags := map[string]any{}
	for name, existing := range s.ErrorBags() {
		bags[name] = jsonShape(existing)
	}
	bags[cmp.Or(bag, DefaultBag)] = jsonShape(fields)

	s.Flash(errorsKey, bags)
}

func jsonShape(fields map[string][]string) map[string]any {
	shaped := make(map[string]any, len(fields))
	for field, messages := range fields {
		list := make([]any, len(messages))
		for i, message := range messages {
			list[i] = message
		}
		shaped[field] = list
	}

	return shaped
}

// Errors returns the errors the previous request flashed for a bag, by
// field. The bag "" is [DefaultBag].
func (s *Session) Errors(bag string) map[string][]string {
	return s.ErrorBags()[cmp.Or(bag, DefaultBag)]
}

// ErrorBags returns every bag of flashed errors, by name.
func (s *Session) ErrorBags() map[string]map[string][]string {
	bags, _ := Value[map[string]map[string][]string](s, errorsKey)
	if bags == nil {
		bags = map[string]map[string][]string{}
	}

	return bags
}

// Token returns the session's CSRF token.
func (s *Session) Token() string {
	token, _ := s.Get(tokenKey).(string)

	return token
}

// RegenerateToken replaces the session's CSRF token.
func (s *Session) RegenerateToken() {
	s.Put(tokenKey, random(idLength))
}

// Regenerate gives the session a new ID and CSRF token, and keeps its data.
// Call it when a visitor signs in, so an ID an attacker planted stops
// working.
func (s *Session) Regenerate() {
	s.RegenerateToken()

	s.mu.Lock()
	defer s.mu.Unlock()

	s.destroyed = append(s.destroyed, s.id)
	s.id = NewID()
}

// Invalidate removes the session's data and gives it a new ID and CSRF
// token, as when a visitor signs out.
func (s *Session) Invalidate() {
	s.Flush()
	s.Regenerate()
}

// Destroyed returns the IDs this session had before [Session.Regenerate] or
// [Session.Invalidate] replaced them. StartSession removes them from the
// store.
func (s *Session) Destroyed() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.destroyed)
}

// PreviousURL returns the URL of the last page the visitor loaded, or "".
func (s *Session) PreviousURL() string {
	url, _ := s.Get(previousURL).(string)

	return url
}

// SetPreviousURL records the URL of the page the visitor loaded.
func (s *Session) SetPreviousURL(url string) {
	s.Put(previousURL, url)
}

func (s *Session) keys(path string) []string {
	value, _ := dot.Get(s.data, path)
	switch value := value.(type) {
	case []string:
		return value
	case []any:
		keys := make([]string, 0, len(value))
		for _, item := range value {
			if key, ok := item.(string); ok {
				keys = append(keys, key)
			}
		}
		return keys
	}

	return nil
}

func (s *Session) setKeys(path string, keys []string) {
	if keys == nil {
		keys = []string{}
	}
	dot.Set(s.data, path, keys)
}

func appendUnique(keys []string, more ...string) []string {
	for _, key := range more {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}

	return keys
}

func without(keys []string, remove ...string) []string {
	return slices.DeleteFunc(slices.Clone(keys), func(key string) bool {
		return slices.Contains(remove, key)
	})
}
