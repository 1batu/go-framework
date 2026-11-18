// Package feature lets you ship code before everyone sees it, such as a new
// API that staff get first, then one customer in a hundred.
//
// A [Flag] is a function that decides the feature's first value for a
// [Scope], such as a user, a team, or the whole application. The [Store]
// keeps that value, so later checks read it back instead of running the
// function again:
//
//	var NewAPI = feature.Define("new_api", func(ctx context.Context, user *models.User) (bool, error) {
//		return user.IsStaff || lottery.Odds(1, 100).Draw(ctx), nil
//	})
//
// [For] checks a feature for a scope, with the context of a request, job,
// command, or test, which carries the application's features:
//
//	active, err := feature.For(user).Active(r, features.NewAPI)
//
// A feature's value is a bool, or a rich value of any type that
// encoding/json encodes, such as a button's color. The zero value is
// inactive: false, "", or a nil pointer.
package feature

import (
	"context"
	"fmt"
	"reflect"
)

// A Scope is what features are checked for, such as a user or a team.
// FeatureScope returns the key the store keeps the scope's values under.
// Keep it stable across deploys, since changing it loses every stored value
// of the type. [KeyOf] builds one:
//
//	func (t *Team) FeatureScope() string {
//		return feature.KeyOf("Team", t.ID)
//	}
//
// A nil pointer is a guest, such as a visitor who isn't logged in.
type Scope interface {
	FeatureScope() string
}

// KeyOf returns the key of the kind value with this ID, as Team|42. Use a
// short kind that never changes, such as the type's name.
func KeyOf(kind string, id any) string {
	return fmt.Sprintf("%s|%v", kind, id)
}

// Global is the scope of application-wide features, which have one value
// for everyone, such as a banner that announces maintenance:
//
//	var MaintenanceBanner = feature.Define("maintenance_banner", func(ctx context.Context, _ feature.Global) (bool, error) {
//		return false, nil
//	})
//
// [Active] and the package's other functions without a scope check them.
type Global struct{}

func (Global) FeatureScope() string {
	return "__laravel_global"
}

// guestKey is the scope guests share, as Laravel's other implementations
// store it.
const guestKey = "__laravel_null"

// A Flag is a feature: a name, and the function that decides its first
// value for a scope of the type S. V is the value's type: bool, or a rich
// value, whose zero value is inactive. [Define] makes one.
//
// Flags are meant to be package-level variables that an application lists
// in laravel.Options.Features, or a package in Registrar.Features. Set them
// up with [Flag.Before] and [Flag.ForGuests] where you define them, not
// while the application runs.
type Flag[S Scope, V any] struct {
	name    string
	resolve func(ctx context.Context, scope S) (V, error)
	before  func(ctx context.Context, scope S) (V, bool)
	guests  bool
}

// Define returns the feature named name, whose function decides its first
// value for each scope. The function runs on a scope's first check, and the
// store keeps what it returns, so later checks read it back. When the
// function fails, the check fails with its error, nothing is stored, and
// the next check runs the function again.
//
// The name is what the store keeps values under, so renaming it loses
// every stored value. The store keeps each value as JSON. A stored value
// that no longer decodes as V, such as after V changes from a string to a
// struct, is decided again and replaced. A guest has the feature inactive, and the function
// doesn't run for one, unless [Flag.ForGuests] says it should.
func Define[S Scope, V any](name string, resolve func(ctx context.Context, scope S) (V, error)) *Flag[S, V] {
	return &Flag[S, V]{name: name, resolve: resolve}
}

// Name returns the name the store keeps the feature's values under.
func (f *Flag[S, V]) Name() string {
	return f.name
}

// Before gives the feature a hook that runs on every check, before the
// stored value is read. When it reports true, its value is the check's,
// and the store keeps the value it had. When it reports false, the stored
// value decides. It returns f:
//
//	var NewCheckout = feature.Define("new_checkout", decideNewCheckout).Before(func(ctx context.Context, user *models.User) (bool, bool) {
//		if os.Getenv("CHECKOUT_PAUSED") != "true" {
//			return false, false
//		}
//		return user.IsStaff, true
//	})
func (f *Flag[S, V]) Before(hook func(ctx context.Context, scope S) (V, bool)) *Flag[S, V] {
	f.before = hook

	return f
}

// ForGuests makes the feature's function and its before hook run for
// guests too, with a nil scope. Every guest shares one stored value. It
// returns f.
func (f *Flag[S, V]) ForGuests() *Flag[S, V] {
	f.guests = true

	return f
}

// A Definition is a [Flag] whose types are erased, so an application can
// list all of its features in laravel.Options.Features, and find one by
// name with [Find]. Only Flag implements it.
type Definition interface {
	// Name returns the name the store keeps the feature's values under.
	Name() string

	scope() reflect.Type
	lookupAny(ctx context.Context, f *Features, scope any) (value any, key string, decided bool)
	settleAny(ctx context.Context, f *Features, scope any, key string, stored []byte, found bool) (any, error)
	valueAny(ctx context.Context, f *Features, scope any) (any, error)
	setAny(ctx context.Context, f *Features, scope any, value any) error
}

func (f *Flag[S, V]) scope() reflect.Type {
	return reflect.TypeFor[S]()
}

// isGuest reports whether the scope is a nil pointer, or another nil value
// that has no key.
func isGuest[S Scope](scope S) bool {
	v := reflect.ValueOf(scope)
	switch v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice:
		return v.IsNil()
	}

	return false
}

func keyOf[S Scope](scope S) string {
	if isGuest(scope) {
		return guestKey
	}

	return scope.FeatureScope()
}

// isZero reports whether the value is its type's zero value, which is
// inactive.
func isZero[V any](value V) bool {
	return reflect.ValueOf(&value).Elem().IsZero()
}
