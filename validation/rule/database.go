package rule

import (
	"context"

	"github.com/laravel/go-framework/validation"
)

// Unique fails when a row of table already has the field's value in
// column, such as an email address that's taken:
//
//	"email": {rule.Required, rule.Email, rule.Unique("users", "email")},
//
// The rule queries the validator's database, which r.Validate sets to the
// request's. The comparison follows the column's collation, so a MySQL
// column that ignores case finds Taylor@example.com in a row that holds
// taylor@example.com, while PostgreSQL compares text exactly.
func Unique(table, column string) UniqueRule {
	return UniqueRule{table: table, column: column}
}

// A UniqueRule is the rule that [Unique] returns.
type UniqueRule struct {
	table, column string
	ignoring      bool
	ignore        any
}

// Ignore returns the rule without the row whose id column is id, such as
// the user whose profile is being updated, so their own email address
// isn't taken:
//
//	r.Validate(&form, validation.Rules{
//		"email": {rule.Unique("users", "email").Ignore(user.ID)},
//	})
func (u UniqueRule) Ignore(id any) UniqueRule {
	u.ignoring, u.ignore = true, id

	return u
}

func (u UniqueRule) Validate(ctx context.Context, f validation.Field) error {
	value, ok := comparable(f)
	if !ok {
		return &validation.Failure{Rule: "unique"}
	}

	q := f.DB().Table(u.table).Where(u.column, "=", value)
	if u.ignoring {
		q = q.Where("id", "<>", u.ignore)
	}
	taken, err := q.Exists(ctx)
	if err != nil || !taken {
		return err
	}

	return &validation.Failure{Rule: "unique"}
}

// Exists fails unless a row of table has the field's value in column, such
// as a team the user picked:
//
//	"team_id": {rule.Required, rule.Exists("teams", "id")},
//
// To check each item of a list, give the rule to the items, as in
// "tag_ids.*". That runs one query for each item, so limit the list with
// [Max] and stop at its first failure with [Bail].
func Exists(table, column string) validation.Rule {
	return Func(func(ctx context.Context, f validation.Field) error {
		value, ok := comparable(f)
		if !ok {
			return &validation.Failure{Rule: "exists"}
		}

		found, err := f.DB().Table(table).Where(column, "=", value).Exists(ctx)
		if err != nil || found {
			return err
		}

		return &validation.Failure{Rule: "exists"}
	})
}

// comparable returns the field's value for a query to compare with a
// column. A list, an object, or an upload has no value to compare.
func comparable(f validation.Field) (any, bool) {
	switch f.Value.(type) {
	case string, float64, bool:
		return f.Value, true
	}

	return nil, false
}
