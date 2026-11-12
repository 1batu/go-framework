package laraveltest

import (
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/feature"
)

// A Faker stands in for one of the application's services in a test, such
// as a mailtest.Fake. [Fake] installs it.
type Faker interface {
	// Install puts the fake in the options in place of the service.
	Install(options *laravel.Options)
}

// Fake builds the application with these fakes in place of its services.
// Make each fake first, keep it, and assert on it once the test has run:
//
//	mail := mailtest.New(t)
//	events := eventtest.New(t, eventtest.Only(events.OrderPlaced{}))
//	client := laraveltest.New(t, bootstrap.Options(), laraveltest.Fake(mail, events))
//
//	client.Post("/orders", order).AssertRedirect("/orders/1")
//
//	mail.AssertSent[mails.OrderConfirmed]()
//	events.AssertDispatched[events.OrderPlaced]()
func Fake(fakes ...Faker) Option {
	return func(t testing.TB, setup *Setup) {
		for _, fake := range fakes {
			fake.Install(&setup.Options)
		}
	}
}

// FakeFeature pins flag to value for every scope, in place of its stored
// and resolved values, from the moment the application is built:
//
//	client := laraveltest.New(t, bootstrap.Options(), laraveltest.FakeFeature(features.NewAPI, true))
//
// To change a flag partway through a test, use client.App().Features().Fake.
func FakeFeature[S feature.Scope, V any](flag *feature.Flag[S, V], value V) Option {
	return func(t testing.TB, setup *Setup) {
		setup.Built(func(client *Client) {
			client.App().Features().Fake(flag, value)
		})
	}
}
