package laraveltest

import (
	"hash/fnv"
	"sync"

	"github.com/laravel/go-framework/factory"
)

// Create inserts the model that a factory builds, with each of states
// applied in order, through the client's database, and returns it with its
// ID. An error fails the test:
//
//	user := client.Create(factories.User)
//	unverified := client.Create(factories.User, factories.Unverified)
//	post := client.Create(factories.Post, func(p *models.Post) { p.UserID = user.ID })
func (c *Client) Create[M any](definition func(fake *factory.Faker) M, states ...func(m *M)) M {
	c.t.Helper()

	m, err := factory.Create(c.t.Context(), c.db, c.Faker(), definition, states...)
	if err != nil {
		c.t.Fatalf("creating a %T with a factory: %v", m, err)
	}

	return m
}

// CreateMany inserts count models that a factory builds, as [Client.Create]
// does, in one transaction.
func (c *Client) CreateMany[M any](count int, definition func(fake *factory.Faker) M, states ...func(m *M)) []M {
	c.t.Helper()

	models, err := factory.CreateMany(c.t.Context(), c.db, c.Faker(), count, definition, states...)
	if err != nil {
		var m M
		c.t.Fatalf("creating %d of %T with a factory: %v", count, m, err)
	}

	return models
}

// Make returns the model that a factory builds, with each of states
// applied, without inserting it, for code that takes a model, such as a
// policy.
func (c *Client) Make[M any](definition func(fake *factory.Faker) M, states ...func(m *M)) M {
	return factory.Make(c.Faker(), definition, states...)
}

// fakers holds the faker of each running test, which every client of the
// test shares.
var fakers sync.Map

// Faker returns the test's faker, which [Client.Create] and the other
// factory methods pass to factories. It hashes passwords with the
// application's hasher, and its values are seeded from the test's name, so
// a test that fails gets the same values when it runs again.
//
// Every client of a test shares one faker, so values from Unique don't
// repeat across the test's clients.
func (c *Client) Faker() *factory.Faker {
	if fake, ok := fakers.Load(c.t); ok {
		return fake.(*factory.Faker)
	}

	name := fnv.New64a()
	name.Write([]byte(c.t.Name()))
	fake, loaded := fakers.LoadOrStore(c.t, &factory.Faker{Hasher: c.app.Hasher(), Seed: name.Sum64()})
	if !loaded {
		c.t.Cleanup(func() { fakers.Delete(c.t) })
	}

	return fake.(*factory.Faker)
}
