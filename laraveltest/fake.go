package laraveltest

import (
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/feature"
	"github.com/laravel/go-framework/lottery"
)

// FakeFeature pins flag to value for every scope, in place of its stored
// and resolved values, from the moment the application is built:
//
//	client := laraveltest.New(t, bootstrap.Options(), laraveltest.FakeFeature(features.NewAPI, true))
//
// To change a flag partway through a test, use feature.Fake with
// client.Context().
func FakeFeature[S feature.Scope, V any](flag *feature.Flag[S, V], value V) Option {
	return fakeFeature[S, V]{flag, value}
}

type fakeFeature[S feature.Scope, V any] struct {
	flag  *feature.Flag[S, V]
	value V
}

func (fakeFeature[S, V]) Install(testing.TB, *laravel.Options) {}

func (f fakeFeature[S, V]) built(client *Client) {
	feature.Fake(client.Context(), f.flag, f.value)
}

// Lottery decides the application's lottery draws in place of chance,
// including the draw that cleans up expired sessions:
//
//	client := laraveltest.New(t, bootstrap.Options(), laraveltest.Lottery(lottery.AlwaysWin))
//
// Each test's application has its own results, so tests that run in
// parallel don't decide each other's draws.
func Lottery(results lottery.Results) Option {
	return OptionFunc(func(t testing.TB, options *laravel.Options) {
		options.Lottery = results
	})
}
