package db

import (
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/laravel/go-framework/crypt"
)

// WithEncrypter returns a copy of d that encrypts and decrypts
// [crypt.Encrypted] values with encrypter. A query binds an Encrypted value
// as its ciphertext, and decrypts a column it scans into an Encrypted field.
// The application gives its connections its encrypter this way.
func (d *DB) WithEncrypter(encrypter *crypt.Encrypter) *DB {
	with := *d
	with.encrypter = encrypter

	return &with
}

var errNoEncrypter = errors.New("db: a crypt.Encrypted column needs an encrypter, but this connection has none; the application's connections have its encrypter when APP_KEY holds a valid key, and a connection you open yourself takes one from WithEncrypter")

// encryptedValue is a [crypt.Encrypted], which a query binds as its
// ciphertext.
type encryptedValue interface {
	Encrypt(*crypt.Encrypter) (string, error)
}

// encryptedColumn is a pointer to a [crypt.Encrypted], which a query scans
// a column into by decrypting it.
type encryptedColumn interface {
	Decrypt(*crypt.Encrypter, string) error
}

var encryptedColumnType = reflect.TypeFor[encryptedColumn]()

// encrypt returns args with each [crypt.Encrypted] replaced by its
// ciphertext, and a nil pointer to one by NULL.
func (d *DB) encrypt(args []any) ([]any, error) {
	var encrypted []any
	for i, arg := range args {
		value, ok := arg.(encryptedValue)
		if !ok {
			continue
		}
		if encrypted == nil {
			encrypted = slices.Clone(args)
		}
		if v := reflect.ValueOf(arg); v.Kind() == reflect.Pointer && v.IsNil() {
			encrypted[i] = nil
			continue
		}
		if d.encrypter == nil {
			return nil, errNoEncrypter
		}
		ciphertext, err := value.Encrypt(d.encrypter)
		if err != nil {
			return nil, err
		}
		encrypted[i] = ciphertext
	}
	if encrypted == nil {
		return args, nil
	}

	return encrypted, nil
}

// target returns what a query scans a column into for the addressable v:
// v's address, for a [crypt.Encrypted] or a pointer to one, a scanner
// that decrypts the column into it, and for a type with text methods, such
// as uuid.UUID, or a pointer to one, a scanner that unmarshals the text. On
// SQLite, a time scans through [sqliteTime].
func (d *DB) target(v reflect.Value) any {
	if d.dialect == SQLite && (v.Type() == timeType || v.Type() == reflect.PointerTo(timeType)) {
		return sqliteTime{v}
	}
	if t := v.Type(); textual(t) || t.Kind() == reflect.Pointer && textual(t.Elem()) {
		return unmarshaling{v}
	}
	ptr := v.Addr().Interface()
	if _, ok := ptr.(encryptedColumn); ok {
		return decrypting{v, d.encrypter}
	}
	if v.Kind() == reflect.Pointer {
		if _, ok := reflect.Zero(v.Type()).Interface().(encryptedColumn); ok {
			return decrypting{v, d.encrypter}
		}
	}

	return ptr
}

// decrypting scans an encrypted column into a [crypt.Encrypted] field, or a
// pointer to one, which NULL sets to nil.
type decrypting struct {
	field     reflect.Value
	encrypter *crypt.Encrypter
}

func (d decrypting) Scan(src any) error {
	var payload string
	switch src := src.(type) {
	case nil:
		if d.field.Kind() != reflect.Pointer {
			return fmt.Errorf("db: the column is NULL, which a %s can't hold: declare the field as a *%[1]s", d.field.Type())
		}
		d.field.SetZero()
		return nil
	case string:
		payload = src
	case []byte:
		payload = string(src)
	default:
		return fmt.Errorf("db: an encrypted column holds text, but this one holds a %T", src)
	}
	if d.encrypter == nil {
		return errNoEncrypter
	}

	target := d.field
	if target.Kind() == reflect.Pointer {
		target.Set(reflect.New(target.Type().Elem()))
		target = target.Elem()
	}

	return target.Addr().Interface().(encryptedColumn).Decrypt(d.encrypter, payload)
}
