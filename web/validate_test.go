package web_test

import (
	"net/http"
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
