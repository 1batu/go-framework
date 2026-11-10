package web_test

import (
	"net/http"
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
	return validation.Messages{"name.required": "Who are you?"}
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
		AssertJSONPath("errors.age", []string{"The your age field must be an integer."}).
		AssertJSONPath("errors.nickname", []string{
			"The nick field must not be greater than 10 characters.",
			"The nick field must only contain letters.",
		})
}
