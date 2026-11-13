package web_test

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
	"github.com/laravel/go-framework/web"
)

type updateProfile struct {
	Name     string `json:"name"`
	Age      int    `json:"age"`
	Nickname string `json:"nickname"`
}

func (updateProfile) Rules() validation.Rules {
	return validation.Rules{
		"name":     {rule.Required},
		"nickname": {rule.Max(10)},
	}
}

func (updateProfile) Labels() validation.Labels {
	return validation.Labels{"age": "your age", "nickname": "nick"}
}

func (updateProfile) Messages() validation.Messages {
	return validation.Messages{"name.required": "Who are you?", "age.integer": ":Attribute is a whole number."}
}

func TestValidateUsesTheFormsLabelsAndMessagesThenTheRulesPassedIn(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		var form updateProfile
		if err := r.Validate(&form, validation.Rules{"nickname": {rule.Alpha}}); err != nil {
			return web.Fail(err)
		}

		return web.NoContent()
	})

	c.PostJSON("/", map[string]any{"age": "old", "nickname": "taylor_otwell"}).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSONPath("message", "Who are you? (and 3 more errors)").
		AssertJSONPath("errors.age", []string{"Your age is a whole number."}).
		AssertJSONPath("errors.nickname", []string{
			"The nick field must not be greater than 10 characters.",
			"The nick field must only contain letters.",
		})
}

type storeMonitor struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	limit  int
}

func (form storeMonitor) Rules(r *web.Request) (validation.Rules, error) {
	if r.URL.Query().Has("flags-down") {
		return nil, errors.New("the feature flags can't be read")
	}
	target := []validation.Rule{rule.Required, rule.Max(form.limit)}
	if form.Kind == "http" {
		target = append(target, rule.URL)
	}

	return validation.Rules{"kind": {rule.In("http", "ping")}, "target": target}, nil
}

func TestRulesFromTheRequestSeeTheBoundInputAndTheHandlersFields(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		form := storeMonitor{limit: 20}
		if err := r.Validate(&form); err != nil {
			return web.Fail(err)
		}

		return web.NoContent()
	})

	c.PostJSON("/", map[string]any{"kind": "http", "target": "example.com"}).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSONPath("errors.target", []string{"The target field must be a valid URL."})
	c.PostJSON("/", map[string]any{"kind": "ping", "target": "example.com"}).AssertNoContent()
	c.PostJSON("/", map[string]any{"kind": "ping", "target": "status.example.com.internal"}).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSONPath("errors.target", []string{"The target field must not be greater than 20 characters."})
	c.PostJSON("/?flags-down", map[string]any{"kind": "ping", "target": "example.com"}).
		AssertStatus(http.StatusInternalServerError)
}

type storeOrder struct {
	Items []struct {
		Quantity uint `json:"quantity"`
	} `json:"items"`
}

func (storeOrder) Labels() validation.Labels {
	return validation.Labels{"items.*.quantity": "quantity"}
}

func (storeOrder) Messages() validation.Messages {
	return validation.Messages{"items.*.quantity.integer": "Item #:position needs a whole number."}
}

func TestValueOfTheWrongTypeFailsAsARuleWithTheFormsMessages(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		var form storeOrder
		if err := r.Validate(&form); err != nil {
			return web.Fail(err)
		}

		return web.NoContent()
	})

	c.PostJSON("/", map[string]any{"items": []any{map[string]any{"quantity": 2}, map[string]any{"quantity": "two"}, map[string]any{"quantity": -1}}}).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSONPath("errors", map[string][]string{
			"items.1.quantity": {"Item #2 needs a whole number."},
			"items.2.quantity": {"The quantity field must be at least 0."},
		})
}

type signUp struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
	Terms    bool   `json:"terms"`
}

func (signUp) Rules() validation.Rules {
	return validation.Rules{
		"name":     {rule.Required},
		"email":    {rule.Required},
		"password": {rule.Required},
		"terms":    {rule.Accepted},
	}
}

func TestTheJSONErrorsFollowTheFormsFields(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		var form signUp
		if err := r.Validate(&form); err != nil {
			return web.Fail(err)
		}

		return web.NoContent()
	})

	for range 5 {
		body := c.PostJSON("/", map[string]any{}).AssertStatus(http.StatusUnprocessableEntity).Body
		at := -1
		for _, field := range []string{"name", "email", "password", "terms"} {
			next := strings.Index(body, `"`+field+`":`)
			if next < at {
				t.Fatalf("the errors aren't in the form's order: %s", body)
			}
			at = next
		}
	}
}

// teamNameRules is shared by the forms that name a team. Built by append, it
// has room for one more rule.
var teamNameRules = append([]validation.Rule{rule.Required, rule.String}, rule.AlphaDash)

type renameTeam struct {
	Name string `json:"name"`
}

func (renameTeam) Rules() validation.Rules {
	return validation.Rules{"name": teamNameRules}
}

func TestRulesPassedInDontLeakIntoAnotherRequestsRules(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		limit := 10
		if r.URL.Query().Has("free") {
			limit = 4
		}
		var form renameTeam
		if err := r.Validate(&form, validation.Rules{"name": {rule.Max(limit)}}); err != nil {
			return web.Fail(err)
		}

		return web.NoContent()
	})

	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			path, want := "/", http.StatusNoContent
			if i%2 == 0 {
				path, want = "/?free", http.StatusUnprocessableEntity
			}
			if res := c.PostJSON(path, map[string]any{"name": "laravel"}); res.Status != want {
				t.Errorf("POST %s is %d, want %d", path, res.Status, want)
			}
		})
	}
	wg.Wait()
}

func TestValidateKeepsAJSONIntegerPast2To53Exact(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		var order struct {
			ID       int64   `json:"id"`
			Quantity float64 `json:"quantity"`
			Ref      string  `json:"ref"`
		}
		err := r.Validate(&order, validation.Rules{
			"id":       {rule.Required, rule.Integer, rule.Min(1)},
			"quantity": {rule.Numeric},
			"ref":      {rule.In("9007199254740993")},
		})
		if err != nil {
			return web.Fail(err)
		}

		return web.JSON(map[string]any{"id": order.ID, "quantity": order.Quantity})
	})

	c.PostJSON("/", map[string]any{"id": int64(9007199254740993), "quantity": int64(9007199254740993), "ref": "9007199254740993"}).
		AssertOK().
		AssertJSON(map[string]any{"id": int64(9007199254740993), "quantity": 9007199254740992.0})
}

type Tags []string

type tagPost struct {
	Title string `json:"title"`
	Tags
}

func TestAnEmbeddedFieldThatIsntAStructIsNamedByItsType(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		var form tagPost
		if err := r.Validate(&form, validation.Rules{"Tags": {rule.Max(2)}}); err != nil {
			return web.Fail(err)
		}

		return web.JSON(form.Tags)
	})

	c.PostJSON("/", map[string]any{"title": "Go", "Tags": []string{"web", "go"}}).
		AssertOK().
		AssertJSON([]string{"web", "go"})
	c.PostJSON("/", map[string]any{"title": "Go", "Tags": "web"}).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSONPath("errors", map[string][]string{"Tags": {"The tags field must be a list."}})
}

type editProfile struct {
	Name    validation.Sometimes[string]  `json:"name,omitzero"`
	Bio     validation.Sometimes[*string] `json:"bio,omitzero"`
	Age     validation.Sometimes[int]     `json:"age,omitzero"`
	Address validation.Sometimes[struct {
		City string `json:"city"`
	}] `json:"address,omitzero"`
}

func (editProfile) Rules() validation.Rules {
	return validation.Rules{
		"name":         {rule.Required, rule.Max(5)},
		"bio":          {rule.Max(10)},
		"age":          {rule.Max(120)},
		"address.city": {rule.Required},
	}
}

func TestSometimesSkipsTheRulesOfAFieldTheRequestLeavesOut(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		var form editProfile
		if err := r.Validate(&form); err != nil {
			return web.Fail(err)
		}

		return web.JSON(form)
	})

	c.PatchJSON("/", map[string]any{}).AssertOK().AssertJSON(map[string]any{})
	c.PatchJSON("/", map[string]any{"name": "Tay", "bio": nil}).AssertOK().AssertJSON(map[string]any{"name": "Tay", "bio": nil})

	c.PatchJSON("/", map[string]any{"name": nil, "address": map[string]any{}}).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSONPath("errors.name", []string{"The name field is required."}).
		AssertJSONPath("errors", map[string]any{
			"name":         []any{"The name field is required."},
			"address.city": []any{"The address.city field is required."},
		})

	// A form sends the age as text, which the rules measure as the number
	// the field holds.
	form := c.WithHeader("Accept", "application/json")
	form.Patch("/", url.Values{"age": {"150"}}).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSONPath("errors.age", []string{"The age field must not be greater than 120."})
	form.Patch("/", url.Values{"age": {"old"}}).
		AssertJSONPath("errors.age", []string{"The age field must be an integer."})
}

type issueFilters struct {
	Priority string                       `json:"priority"`
	Assignee int64                        `json:"assignee"`
	Search   validation.Sometimes[string] `json:"q,omitzero"`
	Labels   []int64                      `json:"labels"`
}

func (issueFilters) Rules() validation.Rules {
	return validation.Rules{
		"priority": {rule.In("low", "high")},
		"q":        {rule.Max(5)},
	}
}

func TestValidateLenientDropsTheFieldsThatFail(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		var filters issueFilters
		if err := r.ValidateLenient(&filters); err != nil {
			return web.Fail(err)
		}

		return web.JSON(filters)
	})

	c.Get("/?priority=bogus&assignee=7&q=bookmarked&labels[]=1&labels[]=urgent").
		AssertOK().
		AssertJSON(map[string]any{"priority": "", "assignee": 7, "labels": []int{}})
	c.Get("/?priority=high&assignee=me&q=bug&labels[]=1&labels[]=2").
		AssertOK().
		AssertJSON(map[string]any{"priority": "high", "assignee": 0, "q": "bug", "labels": []int{1, 2}})
}

func TestInvalidAnswersAsAFailedValidation(t *testing.T) {
	c := client(t, func(r *web.Request) *web.Response {
		return web.Invalid("starts_on", "The arrival date can't be in the past.")
	})

	c.PostJSON("/", map[string]any{"starts_on": "2020-01-01"}).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertJSON(map[string]any{
			"message": "The arrival date can't be in the past.",
			"errors":  map[string]any{"starts_on": []string{"The arrival date can't be in the past."}},
		})
}
