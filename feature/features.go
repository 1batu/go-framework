package feature

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
)

// Features checks and changes an application's features. Handlers get one
// from r.Features(), and other code from the application's Features
// method.
//
// A Features remembers every value it reads or decides, so each check of a
// feature for one scope sees the same value and reads the store once. The
// one a request gets lasts for the request. Its methods are safe for
// concurrent use.
type Features struct {
	shared *shared
	memo   *memo
}

// shared is what every Features of one application shares.
type shared struct {
	store Store
	flags map[string]Definition
	// defined holds the flags in name order.
	defined []Definition

	mu    sync.Mutex
	fakes map[string]any
}

// New returns features that keep their values in store, for the flags the
// application defines. It fails when two flags share a name, or a flag has
// none. laravel.New builds the application's features from its options.
func New(store Store, flags ...Definition) (*Features, error) {
	s := &shared{store: store, flags: map[string]Definition{}, fakes: map[string]any{}}
	var errs []error
	for _, flag := range flags {
		name := flag.Name()
		switch _, taken := s.flags[name]; {
		case name == "":
			errs = append(errs, errors.New("feature: a feature needs a name"))
		case taken:
			errs = append(errs, fmt.Errorf("feature: two features are named %s: give one of them another name", name))
		default:
			s.flags[name] = flag
			s.defined = append(s.defined, flag)
		}
	}
	slices.SortFunc(s.defined, func(a, b Definition) int { return cmp.Compare(a.Name(), b.Name()) })

	return &Features{shared: s, memo: &memo{}}, errors.Join(errs...)
}

// Fresh returns features that share f's store, flags, and fakes, and
// remember values of their own. Each request gets fresh features, and so
// does each call to the application's Features method.
func (f *Features) Fresh() *Features {
	return &Features{shared: f.shared, memo: &memo{}}
}

// Store returns the store the features keep their values in.
func (f *Features) Store() Store {
	return f.shared.store
}

// Defined returns every feature the application defines, in name order.
func (f *Features) Defined() []Definition {
	return slices.Clone(f.shared.defined)
}

// Find returns the feature named name, and reports false when the
// application defines none, for code that receives a feature's name as
// text, such as an admin page.
func (f *Features) Find(name string) (Definition, bool) {
	flag, ok := f.shared.flags[name]

	return flag, ok
}

// own panics when the application doesn't list the flag, since listing it
// is part of the program.
func own[S Scope, V any](f *Features, flag *Flag[S, V]) {
	if f.shared.flags[flag.name] != Definition(flag) {
		panic(fmt.Sprintf("feature: %s isn't one of the application's features: add it to laravel.Options.Features, or to Registrar.Features in the package that defines it", flag.name))
	}
}

// For returns the features of one scope, such as a user. A nil pointer is a
// guest:
//
//	if active, err := r.Features().For(user).Active(r.Context(), features.NewAPI); err != nil {
//		return web.Fail(err)
//	} else if active {
//		// ...
//	}
func (f *Features) For[S Scope](scope S) Scoped[S] {
	return Scoped[S]{features: f, scope: scope}
}

// Active reports whether the application-wide feature is active.
func (f *Features) Active[V any](ctx context.Context, flag *Flag[Global, V]) (bool, error) {
	return f.For(Global{}).Active(ctx, flag)
}

// Value returns the application-wide feature's value.
func (f *Features) Value[V any](ctx context.Context, flag *Flag[Global, V]) (V, error) {
	return f.For(Global{}).Value(ctx, flag)
}

// Activate stores true for the application-wide feature.
func (f *Features) Activate(ctx context.Context, flag *Flag[Global, bool]) error {
	return f.For(Global{}).Activate(ctx, flag)
}

// ActivateWith stores the value for the application-wide feature.
func (f *Features) ActivateWith[V any](ctx context.Context, flag *Flag[Global, V], value V) error {
	return f.For(Global{}).ActivateWith(ctx, flag, value)
}

// Deactivate stores the inactive value for the application-wide feature.
func (f *Features) Deactivate[V any](ctx context.Context, flag *Flag[Global, V]) error {
	return f.For(Global{}).Deactivate(ctx, flag)
}

// Forget deletes the application-wide feature's stored value, so the next
// check decides it again.
func (f *Features) Forget[V any](ctx context.Context, flag *Flag[Global, V]) error {
	return f.For(Global{}).Forget(ctx, flag)
}

// All returns the value of every application-wide feature, by name.
func (f *Features) All(ctx context.Context) (map[string]any, error) {
	return f.For(Global{}).All(ctx)
}

// Load reads the feature's values for many scopes with one store read, and
// decides the missing ones, so later checks for those scopes don't read the
// store. Scopes f has already checked keep their values:
//
//	if err := r.Features().Load(r.Context(), features.BillingV2, teams...); err != nil {
//		return web.Fail(err)
//	}
func (f *Features) Load[S Scope, V any](ctx context.Context, flag *Flag[S, V], scopes ...S) error {
	own(f, flag)
	keys := map[string]S{}
	for _, scope := range scopes {
		if isGuest(scope) {
			continue
		}
		key := scope.FeatureScope()
		if _, ok := f.memo.get(flag.name, key); !ok {
			keys[key] = scope
		}
	}
	if len(keys) == 0 {
		return nil
	}

	names := make([]string, 0, len(keys))
	for key := range keys {
		names = append(names, key)
	}
	slices.Sort(names)
	stored, err := f.shared.store.Get(ctx, []string{flag.name}, names)
	if err != nil {
		return err
	}
	for _, key := range names {
		raw, found := stored[Pair{Feature: flag.name, Scope: key}]
		if _, err := flag.settle(ctx, f, keys[key], key, raw, found); err != nil {
			return err
		}
	}

	return nil
}

// Everyone returns changes to a feature's stored values for every scope at
// once.
func (f *Features) Everyone() Everyone {
	return Everyone{features: f}
}

// Fake makes every check of the feature return value, for every scope, for
// the rest of the application's life, without reading or writing the
// store. It's meant for tests, where each test builds an application of its
// own:
//
//	client.Features().Fake(features.NewAPI, true)
func (f *Features) Fake[S Scope, V any](flag *Flag[S, V], value V) {
	own(f, flag)
	f.shared.setFake(flag.name, &fake[S, V]{value: value})
}

// FakeUsing makes every check of the feature return what using returns
// for the scope, so a test gives scopes different values. It runs on every
// check, and nothing is stored. Like the feature's function, it doesn't run
// for a guest unless the feature is for guests:
//
//	client.Features().FakeUsing(features.NewAPI, func(user *models.User) bool {
//		return user.ID == 1
//	})
func (f *Features) FakeUsing[S Scope, V any](flag *Flag[S, V], using func(scope S) V) {
	own(f, flag)
	f.shared.setFake(flag.name, &fake[S, V]{using: using})
}

type fake[S Scope, V any] struct {
	value V
	using func(scope S) V
}

func (s *shared) setFake(name string, fake any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fakes[name] = fake
}

func (s *shared) fake(name string) any {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.fakes[name]
}

// Scoped is the features of one scope, from [Features.For]. Each method
// takes a feature of the scope's type, which the compiler checks, or a
// [Definition], whose scope type the method checks when it runs.
type Scoped[S Scope] struct {
	features *Features
	scope    S
}

// Active reports whether the feature is active for the scope: true, or a
// rich value other than the zero value.
func (s Scoped[S]) Active[V any](ctx context.Context, flag *Flag[S, V]) (bool, error) {
	value, err := s.Value(ctx, flag)

	return err == nil && !isZero(value), err
}

// Value returns the feature's value for the scope:
//
//	color, err := r.Features().For(user).Value(r.Context(), features.PurchaseButton)
func (s Scoped[S]) Value[V any](ctx context.Context, flag *Flag[S, V]) (V, error) {
	own(s.features, flag)

	return flag.value(ctx, s.features, s.scope)
}

// Activate stores true for the scope.
func (s Scoped[S]) Activate(ctx context.Context, flag *Flag[S, bool]) error {
	own(s.features, flag)

	return flag.write(ctx, s.features, s.scope, true)
}

// ActivateWith stores the rich value for the scope. The zero value is
// inactive, so store it with [Scoped.Deactivate] instead.
func (s Scoped[S]) ActivateWith[V any](ctx context.Context, flag *Flag[S, V], value V) error {
	own(s.features, flag)
	if isZero(value) {
		return fmt.Errorf("feature: %s can't activate with the zero value, which is inactive: call Deactivate", flag.name)
	}

	return flag.write(ctx, s.features, s.scope, value)
}

// Deactivate stores the inactive value for the scope: false, or the zero
// value.
func (s Scoped[S]) Deactivate[V any](ctx context.Context, flag *Flag[S, V]) error {
	own(s.features, flag)
	var zero V

	return flag.write(ctx, s.features, s.scope, zero)
}

// Forget deletes the scope's stored value, so the next check decides it
// again.
func (s Scoped[S]) Forget[V any](ctx context.Context, flag *Flag[S, V]) error {
	own(s.features, flag)

	return flag.forget(ctx, s.features, s.scope)
}

// All returns the value of every feature of the scope's type, by name,
// reading the stored values with one store read. An inactive value is
// false, so the map encodes as JSON that pages may read, as in
// {"new_api": true, "purchase-button": "seafoam-green"}.
func (s Scoped[S]) All(ctx context.Context) (map[string]any, error) {
	f := s.features
	values := map[string]any{}
	type missing struct {
		flag Definition
		key  string
	}
	var wanted []missing
	var names, keys []string
	for _, flag := range f.shared.defined {
		if flag.scope() != reflect.TypeFor[S]() {
			continue
		}
		value, key, decided := flag.lookupAny(ctx, f, s.scope)
		if decided {
			values[flag.Name()] = shown(value)
			continue
		}
		wanted = append(wanted, missing{flag, key})
		names = append(names, flag.Name())
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	if len(wanted) == 0 {
		return values, nil
	}

	stored, err := f.shared.store.Get(ctx, names, keys)
	if err != nil {
		return nil, err
	}
	for _, m := range wanted {
		raw, found := stored[Pair{Feature: m.flag.Name(), Scope: m.key}]
		value, err := m.flag.settleAny(ctx, f, s.scope, m.key, raw, found)
		if err != nil {
			return nil, err
		}
		values[m.flag.Name()] = shown(value)
	}

	return values, nil
}

// shown is how [Scoped.All] lists a value: false when it's inactive.
func shown(value any) any {
	if value == nil || reflect.ValueOf(value).IsZero() {
		return false
	}

	return value
}

// ValueOf returns the value of a feature found by name, as [Scoped.Value]
// does. It fails when the feature is for another scope type.
func (s Scoped[S]) ValueOf(ctx context.Context, flag Definition) (any, error) {
	if err := s.fits(flag); err != nil {
		return nil, err
	}
	value, err := flag.valueAny(ctx, s.features, s.scope)

	return shown(value), err
}

// Set stores a value of a feature found by name, such as one an admin page
// sends as JSON. The value must fit the feature's type: a bool, or what the
// rich value encodes as. False, nil, and the zero value deactivate the
// feature. A value that doesn't fit is a [*ValueError], and nothing is
// stored. It fails when the feature is for another scope type.
func (s Scoped[S]) Set(ctx context.Context, flag Definition, value any) error {
	if err := s.fits(flag); err != nil {
		return err
	}
	if value == false {
		value = nil
	}

	return flag.setAny(ctx, s.features, s.scope, value)
}

func (s Scoped[S]) fits(flag Definition) error {
	if s.features.shared.flags[flag.Name()] != flag {
		panic(fmt.Sprintf("feature: %s isn't one of the application's features: add it to laravel.Options.Features, or to Registrar.Features in the package that defines it", flag.Name()))
	}
	if want := flag.scope(); want != reflect.TypeFor[S]() {
		return fmt.Errorf("feature: %s is checked for %s, not %s", flag.Name(), want, reflect.TypeFor[S]())
	}

	return nil
}

// Everyone changes a feature's stored values for every scope at once, from
// [Features.Everyone]. Scopes without a stored value still decide the
// feature on their next check, so change the feature's function too when a
// rollout is final.
type Everyone struct {
	features *Features
}

// Activate stores true over every stored value of the feature.
func (e Everyone) Activate[S Scope](ctx context.Context, flag *Flag[S, bool]) error {
	own(e.features, flag)

	return updateAll(ctx, e.features, flag.name, true)
}

// ActivateWith stores the rich value over every stored value of the
// feature.
func (e Everyone) ActivateWith[S Scope, V any](ctx context.Context, flag *Flag[S, V], value V) error {
	own(e.features, flag)
	if isZero(value) {
		return fmt.Errorf("feature: %s can't activate with the zero value, which is inactive: call Deactivate", flag.name)
	}

	return updateAll(ctx, e.features, flag.name, value)
}

// Deactivate stores the inactive value over every stored value of the
// feature.
func (e Everyone) Deactivate[S Scope, V any](ctx context.Context, flag *Flag[S, V]) error {
	own(e.features, flag)
	var zero V

	return updateAll(ctx, e.features, flag.name, zero)
}

// Forget deletes every stored value of the feature, so every scope decides
// it again on its next check.
func (e Everyone) Forget[S Scope, V any](ctx context.Context, flag *Flag[S, V]) error {
	own(e.features, flag)
	if err := e.features.shared.store.Purge(ctx, flag.name); err != nil {
		return err
	}
	e.features.memo.forgetFeature(flag.name)

	return nil
}

func updateAll[V any](ctx context.Context, f *Features, name string, value V) error {
	encoded, err := encode(name, value)
	if err != nil {
		return err
	}
	if err := f.shared.store.UpdateAll(ctx, name, encoded); err != nil {
		return err
	}
	f.memo.forgetFeature(name)

	return nil
}

// memo holds the values one Features read or decided.
type memo struct {
	mu     sync.Mutex
	values map[Pair]any
}

func (m *memo) get(feature, scope string) (any, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	value, ok := m.values[Pair{feature, scope}]

	return value, ok
}

// publish keeps the value unless the memo has one already, and returns the
// one it keeps, so checks that race agree.
func (m *memo) publish(feature, scope string, value any) any {
	m.mu.Lock()
	defer m.mu.Unlock()
	if earlier, ok := m.values[Pair{feature, scope}]; ok {
		return earlier
	}
	if m.values == nil {
		m.values = map[Pair]any{}
	}
	m.values[Pair{feature, scope}] = value

	return value
}

func (m *memo) put(feature, scope string, value any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.values == nil {
		m.values = map[Pair]any{}
	}
	m.values[Pair{feature, scope}] = value
}

func (m *memo) forget(feature, scope string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.values, Pair{feature, scope})
}

func (m *memo) forgetFeature(feature string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for pair := range m.values {
		if pair.Feature == feature {
			delete(m.values, pair)
		}
	}
}
