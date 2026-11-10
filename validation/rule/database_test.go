package rule_test

import (
	"strings"
	"testing"

	"github.com/laravel/go-framework/validation"
	"github.com/laravel/go-framework/validation/rule"
)

func TestDatabaseRulesWithoutADatabaseSayHowToGiveThemOne(t *testing.T) {
	v := validation.Validator{Rules: validation.Rules{"email": {rule.Unique("users", "email")}}}

	_, err := v.Validate(t.Context(), validation.Input{Data: map[string]any{"email": "taylor@laravel.com"}})
	if err == nil || !strings.Contains(err.Error(), "set Input.DB, as r.Validate does") {
		t.Errorf("Validate returned %v, want an error that says to set Input.DB", err)
	}
}
