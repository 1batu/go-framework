package factory_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/laravel/go-framework/factory"
	"github.com/laravel/go-framework/hash"
)

func TestFakersWithTheSameSeedMakeTheSameValues(t *testing.T) {
	values := func(fake *factory.Faker) []string {
		return []string{fake.Name(), fake.Email(), fake.Sentence(), fake.UUID(), fake.Alphanumeric(8)}
	}

	first, second := values(&factory.Faker{Seed: 42}), values(&factory.Faker{Seed: 42})
	if strings.Join(first, "|") != strings.Join(second, "|") {
		t.Errorf("two fakers seeded with 42 made %q and %q", first, second)
	}
	if other := values(&factory.Faker{Seed: 43}); strings.Join(first, "|") == strings.Join(other, "|") {
		t.Errorf("fakers seeded with 42 and 43 both made %q", first)
	}
}

func TestFakeValuesHaveTheirShape(t *testing.T) {
	fake := &factory.Faker{Seed: 7}

	for range 200 {
		if email := fake.Email(); !strings.HasSuffix(email, "@example.com") && !strings.HasSuffix(email, "@example.org") && !strings.HasSuffix(email, "@example.net") {
			t.Fatalf("Email returned %q, want an address at a reserved domain", email)
		}
		if n := fake.Number(3, 5); n < 3 || n > 5 {
			t.Fatalf("Number(3, 5) returned %d", n)
		}
		if uuid := fake.UUID(); len(uuid) != 36 || uuid[14] != '4' || !strings.ContainsRune("89ab", rune(uuid[19])) {
			t.Fatalf("UUID returned %q, want a version 4 UUID", uuid)
		}
		if sentence := fake.Sentence(); !strings.HasSuffix(sentence, ".") || strings.ToUpper(sentence[:1]) != sentence[:1] {
			t.Fatalf("Sentence returned %q", sentence)
		}
	}
	if fake.Boolean(0) || !fake.Boolean(100) {
		t.Error("Boolean(0) returned true or Boolean(100) returned false")
	}
	if got := fake.Pick("draft"); got != "draft" {
		t.Errorf("Pick(%q) returned %q", "draft", got)
	}
}

func TestUniqueValuesDontRepeat(t *testing.T) {
	fake := &factory.Faker{Seed: 1}

	// Far more emails than the lists of names can make, so Unique has to
	// add numbers to them...
	seen := map[string]bool{}
	for range 20_000 {
		email := fake.Unique().Email()
		if seen[email] {
			t.Fatalf("Unique().Email returned %q twice", email)
		}
		seen[email] = true
	}

	numbers := map[int]bool{}
	for range 10 {
		numbers[fake.Unique().Number(1, 10)] = true
	}
	if len(numbers) != 10 {
		t.Errorf("ten calls of Unique().Number(1, 10) returned %d different numbers, want 10", len(numbers))
	}
	defer func() {
		if recover() == nil {
			t.Error("Unique().Number(1, 10) didn't panic once it gave out every number")
		}
	}()
	fake.Unique().Number(1, 10)
}

func TestUniqueValuesDontRepeatAcrossGoroutines(t *testing.T) {
	fake := &factory.Faker{}

	var mu sync.Mutex
	seen := map[string]bool{}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 500 {
				name := fake.Unique().Name()
				mu.Lock()
				if seen[name] {
					t.Errorf("Unique().Name returned %q twice", name)
				}
				seen[name] = true
				mu.Unlock()
			}
		})
	}
	wg.Wait()
}

func TestPasswordIsHashedOnceWithTheFakersHasher(t *testing.T) {
	fake := &factory.Faker{Hasher: hash.Hasher{Rounds: 5}}

	hashed := fake.Password()
	if !hash.Check("password", hashed) {
		t.Fatalf("Password returned %q, which isn't a hash of \"password\"", hashed)
	}
	if cost, err := bcrypt.Cost([]byte(hashed)); err != nil || cost != 5 {
		t.Errorf("Password's hash has cost %d (%v), want the hasher's 5 rounds", cost, err)
	}
	if again := fake.Password(); again != hashed {
		t.Errorf("a second Password returned %q, want the first hash %q", again, hashed)
	}
}

type draft struct {
	Title string
	Votes int
}

var drafts = factory.New(func(fake *factory.Faker) draft {
	return draft{Title: fake.Sentence(), Votes: 1}
})

func TestMakeAppliesStatesInOrder(t *testing.T) {
	fake := &factory.Faker{}
	doubled := drafts.State(func(_ *factory.Faker, d *draft) { d.Title = "Draft"; d.Votes = 10 })

	got := doubled.Make(factory.WithFaker(t.Context(), fake), func(d *draft) { d.Votes *= 2 })
	if got != (draft{Title: "Draft", Votes: 20}) {
		t.Errorf("Make returned %+v, want the factory's state, then the call's", got)
	}
	if again := drafts.Make(factory.WithFaker(t.Context(), fake)); again.Votes != 1 {
		t.Errorf("State changed the factory it was called on: Make returned %+v", again)
	}
}

func TestAfterMakingRunsAfterTheStates(t *testing.T) {
	fake := &factory.Faker{}
	counted := drafts.AfterMaking(func(d *draft) { d.Title = fmt.Sprintf("%d votes", d.Votes) })

	if got := counted.Make(factory.WithFaker(t.Context(), fake), func(d *draft) { d.Votes = 7 }); got.Title != "7 votes" {
		t.Errorf("Make returned %+v, want the callback to see the state's votes", got)
	}
}
