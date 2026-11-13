package laraveltest

import (
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/feature"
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
