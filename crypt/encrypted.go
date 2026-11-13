package crypt

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"reflect"
)

// Encrypted is a column that the database stores encrypted with the
// application's key, such as a user's token for another service. An
// Encrypted[string] stores its text, and an Encrypted of another type, such
// as a slice, a map, or a struct, stores its JSON, each encrypted as
// [Encrypter.EncryptString] encrypts it. Store the column as text. Declare
// the field as a pointer when the column is nullable, so that nil is NULL:
//
//	type User struct {
//		ID            int64                     `json:"id"`
//		GitHubToken   *crypt.Encrypted[string]  `json:"-" db:"github_token"`
//		RecoveryCodes crypt.Encrypted[[]string] `json:"-"`
//	}
//
// The db package encrypts an Encrypted value that a query binds, and
// decrypts a column that a query scans into one, with the encrypter of the
// *db.DB that runs the query. The application gives its connections its
// encrypter. A model write also takes the plain value, as in
// db.Values{"github_token": token}.
//
// Decrypting tries the current key, then each previous key, and
// [Encrypted.UsesPreviousKey] reports which one worked. Every write encrypts
// with the current key.
//
// An Encrypted value fails to encode as JSON, and prints as
// Encrypted([redacted]), so its secret doesn't reach a response or a log
// line by accident. Tag the field json:"-".
type Encrypted[T any] struct {
	// Value is the plain value.
	Value T

	previousKey bool
}

// Encrypt returns the value encrypted with the encrypter's current key, as
// its column stores it.
func (e Encrypted[T]) Encrypt(encrypter *Encrypter) (string, error) {
	if value := reflect.ValueOf(&e.Value).Elem(); value.Kind() == reflect.String {
		return encrypter.EncryptString(value.String())
	}

	return encrypter.Encrypt(e.Value)
}

// Decrypt sets the value to what payload, a column's ciphertext, decrypts
// to. It fails as [Encrypter.DecryptString] does, or when the plaintext of
// a value that isn't text doesn't decode as JSON into T.
func (e *Encrypted[T]) Decrypt(encrypter *Encrypter, payload string) error {
	plaintext, previousKey, err := encrypter.decrypt(payload)
	if err != nil {
		return err
	}

	var value T
	if target := reflect.ValueOf(&value).Elem(); target.Kind() == reflect.String {
		target.SetString(string(plaintext))
	} else if err := json.Unmarshal(plaintext, &value); err != nil {
		return fmt.Errorf("crypt: the value decrypted, but it isn't the JSON of a %s: %w", reflect.TypeFor[T](), err)
	}
	e.Value, e.previousKey = value, previousKey

	return nil
}

// UsesPreviousKey reports whether a key in APP_PREVIOUS_KEYS, rather than
// the current key, decrypted the value. Writing the value again encrypts it
// with the current key.
func (e Encrypted[T]) UsesPreviousKey() bool {
	return e.previousKey
}

// MarshalJSON returns an error, so that a model whose Encrypted field isn't
// tagged json:"-" fails to encode instead of revealing the value.
func (Encrypted[T]) MarshalJSON() ([]byte, error) {
	return nil, errors.New(`crypt: an Encrypted value doesn't encode as JSON, so that it stays on the server; tag the field json:"-"`)
}

// Format writes Encrypted([redacted]) for every verb.
func (Encrypted[T]) Format(f fmt.State, _ rune) {
	_, _ = io.WriteString(f, "Encrypted([redacted])")
}
