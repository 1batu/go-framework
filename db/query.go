package db

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A Query is a query on one table, which [Table] starts. Its clause
// methods return a new query, so a query can be kept, extended, and run more
// than once, on the connection of each ctx that runs it:
//
//	active := db.Table("users").Where("active", "=", true)
//	total, err := active.Count(ctx)
//	err = active.OrderBy("name").Limit(20).Get(ctx, &users)
//
// Get and First scan rows into structs by column name: a field's column is
// its name in snake case, so CreatedAt reads created_at, or the name in its
// db tag, as in db:"email_address". Columns without a field are ignored, and
// NULL scans into a pointer field as nil. A query that reads every column,
// with no Select or a Select of whole tables such as "posts.*", fails when
// a field has no column, so a misspelled tag is an error.
//
// Every value is bound as a parameter. Column and table names are quoted, so
// they may come from a list your code checks, but never pass input as an
// operator or a raw expression. A clause that can't be built, such as one
// with an unknown operator, makes the method that runs the query return an
// error.
type Query struct {
	// db is the connection from On, or nil for the connection of the ctx
	// that runs the query.
	db    *DB
	table string
	// from is the subquery that TableSub reads from, under the alias in
	// table, or nil for the table itself.
	from     fragment
	distinct bool
	columns  []fragment
	joins    []fragment
	wheres   []condition
	// groups are the columns that GroupBy groups by.
	groups  []string
	havings []condition
	orders  []order
	// limit is the most rows to read, or nil for every row.
	limit  *int
	offset int
	// limitPer is the column whose groups limit and offset count, or "" for
	// every row together.
	limitPer string
	lock     string
	// wait is what a locking read does about rows that another
	// transaction locked: "" waits, and "nowait" and "skip locked" don't.
	wait   string
	unions []union
	err    error
}

// A union is another query whose rows a query adds to its own.
type union struct {
	query *Query
	all   bool
}

// A fragment is a clause's SQL, which it writes for the dialect of the
// connection that runs the query.
type fragment func(conn *DB) (Expr, error)

// fixed returns a fragment that's the same SQL on every dialect.
func fixed(sql string, args ...any) fragment {
	expr := expanded(sql, args)

	return func(*DB) (Expr, error) { return expr, expr.err }
}

// quoted returns a fragment that's an identifier, quoted for the dialect,
// with suffix after it.
func quoted(identifier, suffix string) fragment {
	return func(conn *DB) (Expr, error) { return Expr{SQL: conn.quote(identifier) + suffix}, nil }
}

type condition struct {
	boolean string
	sql     fragment
}

// An order sorts the rows by its SQL. For cursor pagination, column and
// desc name what an OrderBy sorts by. A raw order has no column.
type order struct {
	column string
	desc   bool
	sql    fragment
}

// An Expr is a piece of raw SQL and the values bound to its ? placeholders.
// Write ?? for a literal question mark.
type Expr struct {
	SQL  string
	Args []any
	// err is why the expression can't be written, such as an empty [In].
	err error
}

// Raw returns raw SQL to use as a column, a condition, or a value:
//
//	db.Table("posts").Update(ctx, db.Values{"views": db.Raw("views + ?", 1)})
//
// An argument that's an Expr itself, such as one from [In], writes its SQL
// in place of its ?.
func Raw(sql string, args ...any) Expr {
	return expanded(sql, args)
}

// Values are a row's columns and their values, for inserts and updates. A
// value may be an [Expr].
type Values map[string]any

// On returns a copy of the query that runs on conn, rather than on the
// connection of the ctx that runs it, for code that holds a *DB, such as
// one from [Open]:
//
//	err := db.Table("users").On(conn).Get(ctx, &users)
func (q *Query) On(conn *DB) *Query {
	c := q.clone()
	c.db = conn

	return c
}

// conn returns the connection the query runs on with ctx.
func (q *Query) conn(ctx context.Context) *DB {
	if q.db != nil {
		return q.db
	}

	return connection(ctx, "a db.Table query")
}

func (q *Query) clone() *Query {
	c := *q
	c.columns = slices.Clone(q.columns)
	c.joins = slices.Clone(q.joins)
	c.wheres = slices.Clone(q.wheres)
	c.groups = slices.Clone(q.groups)
	c.havings = slices.Clone(q.havings)
	c.orders = slices.Clone(q.orders)
	c.unions = slices.Clone(q.unions)

	return &c
}

func (q *Query) fail(err error) *Query {
	c := q.clone()
	if c.err == nil {
		c.err = err
	}

	return c
}

// Select names the columns to read, which may have aliases, as in
// "users.name as author", and JSON paths, as in "options->language as
// language". A query without Select reads every column.
func (q *Query) Select(columns ...string) *Query {
	c := q.clone()
	for _, column := range columns {
		c.columns = append(c.columns, func(conn *DB) (Expr, error) {
			d := conn.dialect
			sql, err := d.column(column)
			return Expr{SQL: sql}, err
		})
	}

	return c
}

// Reselect replaces the columns the query reads with columns, as [Query.Select]
// names them, such as to read one column of a query that reads them all.
func (q *Query) Reselect(columns ...string) *Query {
	c := q.clone()
	c.columns = nil

	return c.Select(columns...)
}

// SelectRaw adds a raw column, such as "count(*) as total".
func (q *Query) SelectRaw(sql string, args ...any) *Query {
	c := q.clone()
	c.columns = append(c.columns, fixed(sql, args...))

	return c
}

// Distinct reads each distinct row once. PostgreSQL can't compare json
// columns, so a query that reads one fails there: use jsonb columns.
func (q *Query) Distinct() *Query {
	c := q.clone()
	c.distinct = true

	return c
}

// SelectSub adds a column that's the value of a subquery, under alias:
//
//	posts := db.Table("posts").SelectRaw("count(*)").WhereColumn("posts.user_id", "=", "users.id")
//	err := db.Table("users").Select("name").SelectSub(posts, "posts_count").Get(ctx, &users)
func (q *Query) SelectSub(sub *Query, alias string) *Query {
	c := q.clone()
	c.columns = append(c.columns, subquery(sub, alias))

	return c
}

// TableSub starts a query on the rows of another query, under alias, as
// [Table] starts one on a table:
//
//	totals := db.Table("orders").Select("user_id").SelectRaw("sum(total) as spent").GroupBy("user_id")
//	err := db.TableSub(totals, "totals").Where("spent", ">", 1000).Get(ctx, &customers)
//
// Such a query reads rows only, so an insert, update, or delete fails.
func TableSub(sub *Query, alias string) *Query {
	return &Query{table: alias, from: subquery(sub, alias)}
}

// subquery returns the fragment for a subquery under alias, as in
// (select ...) as "alias".
func subquery(sub *Query, alias string) fragment {
	return func(conn *DB) (Expr, error) {
		sql, args, err := sub.compileSelect(conn)
		return Expr{SQL: "(" + sql + ") as " + conn.dialect.quotePart(alias), Args: args}, err
	}
}

// Join adds an inner join, such as Join("posts", "posts.user_id", "=",
// "users.id").
func (q *Query) Join(table, first, operator, second string) *Query {
	return q.join("inner join", table, first, operator, second)
}

// LeftJoin adds a left join, which keeps the query's rows that no joined
// row matches, with NULL in the joined columns.
func (q *Query) LeftJoin(table, first, operator, second string) *Query {
	return q.join("left join", table, first, operator, second)
}

// RightJoin adds a right join, which keeps the joined table's rows that no
// row of the query matches.
func (q *Query) RightJoin(table, first, operator, second string) *Query {
	return q.join("right join", table, first, operator, second)
}

// CrossJoin adds a cross join, which pairs every row with every row of
// table.
func (q *Query) CrossJoin(table string) *Query {
	c := q.clone()
	c.joins = append(c.joins, func(conn *DB) (Expr, error) {
		return Expr{SQL: "cross join " + conn.quote(table)}, nil
	})

	return c
}

// JoinOn adds an inner join on the conditions that on adds, which may
// compare columns with WhereColumn and values with the other Where
// methods:
//
//	q.LeftJoinOn("refunds as r", func(q *db.Query) *db.Query {
//		return q.WhereColumn("r.order_id", "=", "o.id").Where("r.status", "=", "approved")
//	})
func (q *Query) JoinOn(table string, on func(q *Query) *Query) *Query {
	return q.joinOn("inner join", quoted(table, ""), on)
}

// LeftJoinOn adds a left join on the conditions that on adds.
func (q *Query) LeftJoinOn(table string, on func(q *Query) *Query) *Query {
	return q.joinOn("left join", quoted(table, ""), on)
}

// RightJoinOn adds a right join on the conditions that on adds.
func (q *Query) RightJoinOn(table string, on func(q *Query) *Query) *Query {
	return q.joinOn("right join", quoted(table, ""), on)
}

// JoinSub adds an inner join of a subquery's rows, under alias:
//
//	latest := db.Table("posts").Select("user_id").SelectRaw("max(created_at) as last_posted_at").GroupBy("user_id")
//	q := db.Table("users").JoinSub(latest, "latest", "latest.user_id", "=", "users.id")
func (q *Query) JoinSub(sub *Query, alias, first, operator, second string) *Query {
	return q.joinOn("inner join", subquery(sub, alias), onColumns(first, operator, second))
}

// LeftJoinSub adds a left join of a subquery's rows, under alias.
func (q *Query) LeftJoinSub(sub *Query, alias, first, operator, second string) *Query {
	return q.joinOn("left join", subquery(sub, alias), onColumns(first, operator, second))
}

func (q *Query) join(kind, table, first, operator, second string) *Query {
	return q.joinOn(kind, quoted(table, ""), onColumns(first, operator, second))
}

// onColumns returns the condition of a join that compares two columns.
func onColumns(first, operator, second string) func(q *Query) *Query {
	return func(q *Query) *Query { return q.WhereColumn(first, operator, second) }
}

func (q *Query) joinOn(kind string, source fragment, on func(q *Query) *Query) *Query {
	inner := on(&Query{table: q.table})
	if inner.err != nil {
		return q.fail(inner.err)
	}
	if len(inner.wheres) == 0 {
		return q.fail(fmt.Errorf("db: a %s needs a condition: add one in the function, or use CrossJoin", kind))
	}

	c := q.clone()
	c.joins = append(c.joins, func(conn *DB) (Expr, error) {
		table, err := source(conn)
		if err != nil {
			return Expr{}, err
		}
		condition, args, err := conditionSQL(conn, inner.wheres)

		return Expr{SQL: kind + " " + table.SQL + " on " + condition, Args: append(table.Args, args...)}, err
	})

	return c
}

var operators = []string{"=", "<>", "!=", "<", "<=", ">", ">=", "like", "not like"}

func checkOperator(operator string) (string, error) {
	op := strings.ToLower(strings.TrimSpace(operator))
	if !slices.Contains(operators, op) {
		return "", fmt.Errorf("db: %q isn't an operator: use one of %s", operator, strings.Join(operators, ", "))
	}

	return op, nil
}

// Where adds a condition, such as Where("votes", ">", 100). Comparing with
// nil, as Where("deleted_at", "=", nil), is is null, and "<>" with nil is is
// not null. A value may be an [Expr] or a subquery.
//
// A column may have a path into the JSON document it holds, such as
// Where("options->language", "=", "en"), or "options->languages[0]" for an
// array's element. Compare with the type the document holds: a number for a
// JSON number, and a string for a JSON string.
func (q *Query) Where(column, operator string, value any) *Query {
	return q.where("and", column, operator, value)
}

// OrWhere adds a condition joined to the ones before it with or.
func (q *Query) OrWhere(column, operator string, value any) *Query {
	return q.where("or", column, operator, value)
}

func (q *Query) where(boolean, column, operator string, value any) *Query {
	op, err := checkOperator(operator)
	if err != nil {
		return q.fail(err)
	}

	return q.add(boolean, func(conn *DB) (Expr, error) {
		d := conn.dialect
		left, bind, err := d.compared(column, value)
		if err != nil {
			return Expr{}, err
		}
		if value == nil {
			switch op {
			case "=":
				return Expr{SQL: left + " is null"}, nil
			case "<>", "!=":
				return Expr{SQL: left + " is not null"}, nil
			}
		}

		operand, err := conn.operand(bind(value))

		return Expr{SQL: left + " " + op + " " + operand.SQL, Args: operand.Args}, err
	})
}

// operand returns the SQL for a value: a placeholder, a raw expression, a
// subquery, or a vector.
func (d *DB) operand(value any) (Expr, error) {
	switch v := value.(type) {
	case Expr:
		return v, v.err
	case *Query:
		sql, args, err := v.compileSelect(d)
		return Expr{SQL: "(" + sql + ")", Args: args}, err
	case Vector:
		return vectorValue(d.dialect, v)
	}

	return Expr{SQL: "?", Args: []any{value}}, nil
}

func (q *Query) add(boolean string, sql fragment) *Query {
	c := q.clone()
	c.wheres = append(c.wheres, condition{boolean, sql})

	return c
}

// WhereGroup adds conditions in parentheses, joined to the ones before with
// and:
//
//	q.WhereGroup(func(q *db.Query) *db.Query {
//		return q.Where("role", "=", "admin").OrWhere("votes", ">", 100)
//	})
func (q *Query) WhereGroup(group func(q *Query) *Query) *Query {
	return q.group("and", group)
}

// OrWhereGroup adds conditions in parentheses, joined to the ones before
// with or.
func (q *Query) OrWhereGroup(group func(q *Query) *Query) *Query {
	return q.group("or", group)
}

func (q *Query) group(boolean string, group func(q *Query) *Query) *Query {
	inner := group(&Query{table: q.table})
	if inner.err != nil {
		return q.fail(inner.err)
	}
	if len(inner.wheres) == 0 {
		return q
	}

	return q.add(boolean, parenthesized(inner.wheres))
}

// WhereGroupOn adds conditions in parentheses, joined to the ones before
// with and, that group adds once the query runs, from the connection it
// runs on. It's for clauses that depend on the connection's settings, as
// package model's Has on a morph_to relationship depends on its morphs.
func (q *Query) WhereGroupOn(group func(conn *DB, q *Query) *Query) *Query {
	return q.add("and", func(conn *DB) (Expr, error) {
		inner := group(conn, &Query{table: q.table})
		if inner.err != nil {
			return Expr{}, inner.err
		}
		if len(inner.wheres) == 0 {
			return Expr{SQL: "1 = 1"}, nil
		}

		return parenthesized(inner.wheres)(conn)
	})
}

// Scoped applies scope, which adds clauses to q, and puts the conditions it
// adds in parentheses, so an OrWhere among them can't match rows that the
// conditions before or after them leave out. When q's own conditions have
// an or, they're in parentheses too, so the scope's narrow all of them, as
// Laravel's callScope does. Package model runs a relationship's
// constraints this way.
func (q *Query) Scoped(scope func(q *Query) *Query) *Query {
	scoped := scope(q)
	if scoped.err != nil || len(scoped.wheres) <= len(q.wheres) {
		return scoped
	}

	before := slices.Clone(q.wheres)
	if slices.ContainsFunc(before[min(1, len(before)):], func(c condition) bool { return c.boolean == "or" }) {
		before = []condition{{"and", parenthesized(before)}}
	}
	c := scoped.clone()
	c.wheres = append(before, condition{"and", parenthesized(scoped.wheres[len(q.wheres):])})

	return c
}

// parenthesized returns the conditions as one, in parentheses.
func parenthesized(conditions []condition) fragment {
	return func(conn *DB) (Expr, error) {
		sql, args, err := conditionSQL(conn, conditions)
		return Expr{SQL: "(" + sql + ")", Args: args}, err
	}
}

// WhereIn adds a condition that the column's value is in values, which is a
// slice or a subquery. An empty slice matches no rows.
func (q *Query) WhereIn(column string, values any) *Query {
	return q.whereIn(column, "in", values)
}

// WhereNotIn adds a condition that the column's value isn't in values. An
// empty slice matches every row.
func (q *Query) WhereNotIn(column string, values any) *Query {
	return q.whereIn(column, "not in", values)
}

func (q *Query) whereIn(column, operator string, values any) *Query {
	if sub, ok := values.(*Query); ok {
		return q.add("and", func(conn *DB) (Expr, error) {
			d := conn.dialect
			left, err := d.column(column)
			if err != nil {
				return Expr{}, err
			}
			operand, err := conn.operand(sub)

			return Expr{SQL: left + " " + operator + " " + operand.SQL, Args: operand.Args}, err
		})
	}

	list := reflect.ValueOf(values)
	if list.Kind() != reflect.Slice && list.Kind() != reflect.Array {
		return q.fail(fmt.Errorf("db: WhereIn needs a slice or a subquery, but it was given %T", values))
	}
	if list.Len() == 0 {
		if operator == "in" {
			return q.add("and", fixed("0 = 1"))
		}
		return q.add("and", fixed("1 = 1"))
	}

	values = make([]any, list.Len())
	for i := range values.([]any) {
		values.([]any)[i] = list.Index(i).Interface()
	}

	return q.add("and", func(conn *DB) (Expr, error) {
		d := conn.dialect
		args := slices.Clone(values.([]any))
		left, bind, err := d.compared(column, args...)
		if err != nil {
			return Expr{}, err
		}
		list := make([]string, len(args))
		var bound []any
		for i, arg := range args {
			operand, err := conn.operand(bind(arg))
			if err != nil {
				return Expr{}, err
			}
			list[i] = operand.SQL
			bound = append(bound, operand.Args...)
		}

		return Expr{SQL: left + " " + operator + " (" + strings.Join(list, ", ") + ")", Args: bound}, nil
	})
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// WhereNull adds a condition that the column is null.
func (q *Query) WhereNull(column string) *Query {
	return q.addColumn(column, "%s is null")
}

// WhereNotNull adds a condition that the column isn't null.
func (q *Query) WhereNotNull(column string) *Query {
	return q.addColumn(column, "%s is not null")
}

// addColumn adds a condition on a column, which format places.
func (q *Query) addColumn(column, format string) *Query {
	return q.add("and", func(conn *DB) (Expr, error) {
		d := conn.dialect
		sql, err := d.column(column)
		return Expr{SQL: fmt.Sprintf(format, sql)}, err
	})
}

// WhereBetween adds a condition that the column is from low to high,
// inclusive.
func (q *Query) WhereBetween(column string, low, high any) *Query {
	return q.add("and", func(conn *DB) (Expr, error) {
		d := conn.dialect
		left, bind, err := d.compared(column, low, high)
		if err != nil {
			return Expr{}, err
		}
		from, err := conn.operand(bind(low))
		if err != nil {
			return Expr{}, err
		}
		to, err := conn.operand(bind(high))

		return Expr{SQL: left + " between " + from.SQL + " and " + to.SQL, Args: append(slices.Clone(from.Args), to.Args...)}, err
	})
}

// WhereColumn compares two columns, such as WhereColumn("updated_at", ">",
// "created_at").
func (q *Query) WhereColumn(first, operator, second string) *Query {
	op, err := checkOperator(operator)
	if err != nil {
		return q.fail(err)
	}

	return q.add("and", func(conn *DB) (Expr, error) {
		d := conn.dialect
		left, err := d.column(first)
		if err != nil {
			return Expr{}, err
		}
		right, err := d.column(second)

		return Expr{SQL: left + " " + op + " " + right}, err
	})
}

// WhereExists adds a condition that sub returns a row. sub may refer to
// the query's columns, by naming them with their table:
//
//	orders := db.Table("orders").WhereColumn("orders.user_id", "=", "users.id")
//	customers := db.Table("users").WhereExists(orders)
func (q *Query) WhereExists(sub *Query) *Query {
	return q.exists("exists", sub)
}

// WhereNotExists adds a condition that sub returns no row.
func (q *Query) WhereNotExists(sub *Query) *Query {
	return q.exists("not exists", sub)
}

func (q *Query) exists(operator string, sub *Query) *Query {
	return q.add("and", func(conn *DB) (Expr, error) {
		sql, args, err := sub.compileSelect(conn)
		return Expr{SQL: operator + " (" + sql + ")", Args: args}, err
	})
}

// WhereSub adds a condition that compares the value of a subquery, which
// reads one column of one row, with value:
//
//	plan := db.Table("plans").Select("name").WhereColumn("plans.id", "=", "users.plan_id")
//	pro := db.Table("users").WhereSub(plan, "=", "Pro")
//
// Comparing with nil is is null, as it is for [Query.Where].
func (q *Query) WhereSub(sub *Query, operator string, value any) *Query {
	op, err := checkOperator(operator)
	if err != nil {
		return q.fail(err)
	}

	return q.add("and", func(conn *DB) (Expr, error) {
		left, err := conn.operand(sub)
		if err != nil {
			return Expr{}, err
		}

		return comparison(conn, left, op, value)
	})
}

// comparison returns the condition that left compares with value, where
// nil is NULL.
func comparison(conn *DB, left Expr, op string, value any) (Expr, error) {
	if value == nil {
		switch op {
		case "=":
			return Expr{SQL: left.SQL + " is null", Args: left.Args}, nil
		case "<>", "!=":
			return Expr{SQL: left.SQL + " is not null", Args: left.Args}, nil
		}
	}
	operand, err := conn.operand(value)

	return Expr{SQL: left.SQL + " " + op + " " + operand.SQL, Args: append(slices.Clone(left.Args), operand.Args...)}, err
}

// WhereDistinctFrom adds a condition that the column's value differs from
// value, counting NULL as a value of its own, so it matches the rows where
// one of them is NULL and the other isn't:
//
//	q.WhereDistinctFrom("team_id", teamID)
//
// Where with <> leaves out the rows whose column is NULL.
func (q *Query) WhereDistinctFrom(column string, value any) *Query {
	return q.distinctFrom(column, value, false)
}

// WhereNotDistinctFrom adds a condition that the column's value equals
// value, counting NULL as a value of its own, so NULL matches NULL.
func (q *Query) WhereNotDistinctFrom(column string, value any) *Query {
	return q.distinctFrom(column, value, true)
}

func (q *Query) distinctFrom(column string, value any, negated bool) *Query {
	return q.add("and", func(conn *DB) (Expr, error) {
		d := conn.dialect
		left, bind, err := d.compared(column, value)
		if err != nil {
			return Expr{}, err
		}
		operand, err := conn.operand(bind(value))
		if err != nil {
			return Expr{}, err
		}

		var sql string
		switch {
		case d == Postgres && negated:
			sql = left + " is not distinct from " + operand.SQL
		case d == Postgres:
			sql = left + " is distinct from " + operand.SQL
		case d == SQLite && negated:
			sql = left + " is " + operand.SQL
		case d == SQLite:
			sql = left + " is not " + operand.SQL
		case negated:
			sql = left + " <=> " + operand.SQL
		default:
			sql = "not (" + left + " <=> " + operand.SQL + ")"
		}

		return Expr{SQL: sql, Args: operand.Args}, nil
	})
}

// WhereLike adds a condition that the column matches a like pattern, where
// % matches any text and _ any one character. With caseSensitive false, it
// ignores case on every database: PostgreSQL compares with ilike. With
// caseSensitive true, it tells SUMMER25 from summer25 on every database,
// whatever the column's collation:
//
//	db.Table("coupons").WhereLike("code", "SUMMER%", true)
func (q *Query) WhereLike(column, pattern string, caseSensitive bool) *Query {
	return q.like(column, pattern, caseSensitive, false)
}

// WhereNotLike adds a condition that the column doesn't match a like
// pattern, as [Query.WhereLike] matches it.
func (q *Query) WhereNotLike(column, pattern string, caseSensitive bool) *Query {
	return q.like(column, pattern, caseSensitive, true)
}

func (q *Query) like(column, pattern string, caseSensitive, negated bool) *Query {
	not := ""
	if negated {
		not = " not"
	}

	return q.add("and", func(conn *DB) (Expr, error) {
		d := conn.dialect
		left, err := d.column(column)
		if err != nil {
			return Expr{}, err
		}

		switch {
		case d == Postgres && caseSensitive:
			return Expr{SQL: left + "::text" + not + " like ?", Args: []any{pattern}}, nil
		case d == Postgres:
			return Expr{SQL: left + "::text" + not + " ilike ?", Args: []any{pattern}}, nil
		case d == SQLite && caseSensitive:
			return Expr{SQL: left + not + " glob ?", Args: []any{globPattern(pattern)}}, nil
		case caseSensitive:
			return Expr{SQL: left + not + " like ? collate utf8mb4_bin", Args: []any{pattern}}, nil
		case (d == MySQL || d == MariaDB) && strings.Contains(column, "->"):
			// JSON text has a binary collation, which would respect case.
			return Expr{SQL: "lower(" + left + ")" + not + " like lower(?)", Args: []any{pattern}}, nil
		}

		return Expr{SQL: left + not + " like ?", Args: []any{pattern}}, nil
	})
}

// globPattern returns a like pattern as SQLite's glob pattern, whose glob
// never ignores case.
func globPattern(pattern string) string {
	var sb strings.Builder
	for _, r := range pattern {
		switch r {
		case '%':
			sb.WriteByte('*')
		case '_':
			sb.WriteByte('?')
		case '*', '?', '[':
			sb.WriteString("[" + string(r) + "]")
		default:
			sb.WriteRune(r)
		}
	}

	return sb.String()
}

// WherePast adds a condition that the date and time column is earlier than
// now. Now is when the query runs, on the clock of the context that runs
// it.
func (q *Query) WherePast(column string) *Query {
	return q.where("and", column, "<", clock{})
}

// WhereNowOrPast adds a condition that the date and time column is now or
// earlier.
func (q *Query) WhereNowOrPast(column string) *Query {
	return q.where("and", column, "<=", clock{})
}

// WhereFuture adds a condition that the date and time column is later than
// now.
func (q *Query) WhereFuture(column string) *Query {
	return q.where("and", column, ">", clock{})
}

// WhereNowOrFuture adds a condition that the date and time column is now
// or later.
func (q *Query) WhereNowOrFuture(column string) *Query {
	return q.where("and", column, ">=", clock{})
}

// WhereToday adds a condition that the date and time column falls on
// today's date in UTC, the timezone Laravel stores times in.
func (q *Query) WhereToday(column string) *Query {
	return q.wherePart(datePart, column, "=", clock{today: true})
}

// WhereBeforeToday adds a condition that the date and time column falls on
// a day before today, in UTC.
func (q *Query) WhereBeforeToday(column string) *Query {
	return q.wherePart(datePart, column, "<", clock{today: true})
}

// WhereTodayOrBefore adds a condition that the date and time column falls
// on today or a day before, in UTC.
func (q *Query) WhereTodayOrBefore(column string) *Query {
	return q.wherePart(datePart, column, "<=", clock{today: true})
}

// WhereAfterToday adds a condition that the date and time column falls on
// a day after today, in UTC.
func (q *Query) WhereAfterToday(column string) *Query {
	return q.wherePart(datePart, column, ">", clock{today: true})
}

// WhereTodayOrAfter adds a condition that the date and time column falls
// on today or a day after, in UTC.
func (q *Query) WhereTodayOrAfter(column string) *Query {
	return q.wherePart(datePart, column, ">=", clock{today: true})
}

// WhereDate adds a condition on the date part of a date and time column,
// such as WhereDate("created_at", "=", "2026-10-31"). A [time.Time]
// compares by its date in its own location.
func (q *Query) WhereDate(column, operator string, value any) *Query {
	if t, ok := value.(time.Time); ok {
		value = t.Format(time.DateOnly)
	}

	return q.wherePart(datePart, column, operator, value)
}

// WhereTime adds a condition on the time of day of a date and time column,
// such as WhereTime("created_at", ">=", "17:00:00"). A [time.Time]
// compares by its time of day in its own location.
func (q *Query) WhereTime(column, operator string, value any) *Query {
	if t, ok := value.(time.Time); ok {
		value = t.Format(time.TimeOnly)
	}

	return q.wherePart(timePart, column, operator, value)
}

// WhereYear adds a condition on the year of a date column, such as
// WhereYear("created_at", "=", 2026).
func (q *Query) WhereYear(column, operator string, year int) *Query {
	return q.wherePart(yearPart, column, operator, year)
}

// WhereMonth adds a condition on the month of a date column, from 1 for
// January to 12.
func (q *Query) WhereMonth(column, operator string, month int) *Query {
	return q.wherePart(monthPart, column, operator, month)
}

// WhereDay adds a condition on the day of the month of a date column.
func (q *Query) WhereDay(column, operator string, day int) *Query {
	return q.wherePart(dayPart, column, operator, day)
}

type part int

const (
	datePart part = iota
	timePart
	yearPart
	monthPart
	dayPart
)

func (q *Query) wherePart(p part, column, operator string, value any) *Query {
	op, err := checkOperator(operator)
	if err != nil {
		return q.fail(err)
	}

	return q.add("and", func(conn *DB) (Expr, error) {
		d := conn.dialect
		sql, err := d.column(column)
		if err != nil {
			return Expr{}, err
		}
		operand, err := conn.operand(value)

		return Expr{SQL: d.part(p, sql) + " " + op + " " + operand.SQL, Args: operand.Args}, err
	})
}

// part returns the SQL that takes part of a date and time.
func (d Dialect) part(p part, sql string) string {
	switch d {
	case Postgres:
		return [...]string{
			"(" + sql + ")::date",
			"(" + sql + ")::time",
			"extract(year from " + sql + ")::integer",
			"extract(month from " + sql + ")::integer",
			"extract(day from " + sql + ")::integer",
		}[p]
	case SQLite:
		return [...]string{
			"strftime('%Y-%m-%d', " + sql + ")",
			"strftime('%H:%M:%S', " + sql + ")",
			"cast(strftime('%Y', " + sql + ") as integer)",
			"cast(strftime('%m', " + sql + ") as integer)",
			"cast(strftime('%d', " + sql + ") as integer)",
		}[p]
	}

	return [...]string{"date(", "time(", "year(", "month(", "day("}[p] + sql + ")"
}

// WhereRaw adds a raw condition, joined with and.
func (q *Query) WhereRaw(sql string, args ...any) *Query {
	return q.add("and", fixed("("+sql+")", args...))
}

// OrWhereRaw adds a raw condition, joined with or.
func (q *Query) OrWhereRaw(sql string, args ...any) *Query {
	return q.add("or", fixed("("+sql+")", args...))
}

// GroupBy groups the rows by the columns.
func (q *Query) GroupBy(columns ...string) *Query {
	c := q.clone()
	c.groups = append(c.groups, columns...)

	return c
}

// HavingRaw adds a raw condition on the groups.
func (q *Query) HavingRaw(sql string, args ...any) *Query {
	c := q.clone()
	c.havings = append(c.havings, condition{"and", fixed("("+sql+")", args...)})

	return c
}

// Having adds a condition on the groups, joined with and. column is a
// grouped column, or an aggregate of one: count(*), count(column),
// count(distinct column), sum(column), avg(column), min(column), or
// max(column):
//
//	db.Table("orders").Select("user_id").GroupBy("user_id").Having("sum(total)", ">=", 1000)
//
// Write the aggregate rather than its alias from Select, since PostgreSQL
// can't refer to an alias there.
func (q *Query) Having(column, operator string, value any) *Query {
	return q.having("and", column, operator, value)
}

// OrHaving adds a condition on the groups, joined with or.
func (q *Query) OrHaving(column, operator string, value any) *Query {
	return q.having("or", column, operator, value)
}

func (q *Query) having(boolean, column, operator string, value any) *Query {
	op, err := checkOperator(operator)
	if err != nil {
		return q.fail(err)
	}

	c := q.clone()
	c.havings = append(c.havings, condition{boolean, func(conn *DB) (Expr, error) {
		left, err := conn.dialect.aggregated(column)
		if err != nil {
			return Expr{}, err
		}

		return comparison(conn, Expr{SQL: left}, op, value)
	}})

	return c
}

var aggregate = regexp.MustCompile(`(?i)^(count|sum|avg|min|max)\(\s*(distinct\s+)?(.+?)\s*\)$`)

// aggregated returns the SQL for a column, or for an aggregate of one, as
// [Query.Having] takes it.
func (d Dialect) aggregated(column string) (string, error) {
	m := aggregate.FindStringSubmatch(strings.TrimSpace(column))
	if m == nil {
		return d.column(column)
	}
	function, distinct, inner := strings.ToLower(m[1]), strings.ToLower(m[2]), m[3]
	if inner == "*" {
		if function != "count" || distinct != "" {
			return "", fmt.Errorf("db: %s isn't an aggregate: only count takes *", column)
		}
		return "count(*)", nil
	}
	sql, err := d.column(inner)
	if distinct != "" {
		sql = "distinct " + sql
	}

	return function + "(" + sql + ")", err
}

// OrderBy sorts the rows by the column, smallest first. Each later OrderBy
// sorts the rows the earlier ones leave tied. A column with a JSON path
// sorts numbers as numbers, except on MariaDB, which sorts the JSON's text.
func (q *Query) OrderBy(column string) *Query {
	return q.orderBy(column, false)
}

// OrderByDesc sorts the rows by the column, largest first.
func (q *Query) OrderByDesc(column string) *Query {
	return q.orderBy(column, true)
}

func (q *Query) orderBy(column string, desc bool) *Query {
	direction := " asc"
	if desc {
		direction = " desc"
	}

	return q.order(order{column, desc, func(conn *DB) (Expr, error) {
		d := conn.dialect
		sql, err := d.ordered(column)
		return Expr{SQL: sql + direction}, err
	}})
}

// A Direction is the way rows sort: [Asc], smallest first, or [Desc],
// largest first.
type Direction int

const (
	// Asc sorts smallest first.
	Asc Direction = iota
	// Desc sorts largest first.
	Desc
)

func (d Direction) String() string {
	if d == Desc {
		return "desc"
	}

	return "asc"
}

// ParseDirection reads a direction from input, such as a query string's
// sort=desc: asc or desc, in any case. Anything else, including "", is a
// [*DirectionError], which responds with a 400, so give a parameter the
// request may leave out a default:
//
//	direction, err := db.ParseDirection(cmp.Or(r.Query("direction"), "asc"))
//	if err != nil {
//		return web.Fail(err)
//	}
//	q = q.OrderByDirection("name", direction)
func ParseDirection(s string) (Direction, error) {
	switch strings.ToLower(s) {
	case "asc":
		return Asc, nil
	case "desc":
		return Desc, nil
	}

	return Asc, &DirectionError{Input: s}
}

// DirectionError is the error for a sort direction that isn't asc or desc.
type DirectionError struct {
	Input string
}

func (e *DirectionError) Error() string {
	return fmt.Sprintf("db: the sort direction must be asc or desc, but it was %q", e.Input)
}

// StatusCode returns 400.
func (e *DirectionError) StatusCode() int { return 400 }

// OrderByDirection sorts the rows by the column in direction.
func (q *Query) OrderByDirection(column string, direction Direction) *Query {
	return q.orderBy(column, direction == Desc)
}

// InOrderOf sorts the rows by where the column's value is in values, with
// the rows whose value isn't there last, such as tickets by the order a
// support team works through their statuses:
//
//	db.Table("tickets").InOrderOf("status", "escalated", "open", "pending").OrderBy("id")
//
// A nil value matches NULL. No values sorts nothing. Cursor pagination
// and unions can't sort this way.
func (q *Query) InOrderOf(column string, values ...any) *Query {
	if len(values) == 0 {
		return q
	}

	return q.order(order{sql: func(conn *DB) (Expr, error) {
		d := conn.dialect
		left, bind, err := d.compared(column, values...)
		if err != nil {
			return Expr{}, err
		}
		var sb strings.Builder
		var args []any
		sb.WriteString("case")
		for i, value := range values {
			if value == nil {
				fmt.Fprintf(&sb, " when %s is null then %d", left, i)
				continue
			}
			operand, err := conn.operand(bind(value))
			if err != nil {
				return Expr{}, err
			}
			fmt.Fprintf(&sb, " when %s = %s then %d", left, operand.SQL, i)
			args = append(args, operand.Args...)
		}
		fmt.Fprintf(&sb, " else %d end", len(values))

		return Expr{SQL: sb.String(), Args: args}, nil
	}})
}

// InRandomOrder sorts the rows in a random order.
func (q *Query) InRandomOrder() *Query {
	return q.order(order{sql: func(conn *DB) (Expr, error) {
		if conn.dialect == MySQL || conn.dialect == MariaDB {
			return Expr{SQL: "rand()"}, nil
		}
		return Expr{SQL: "random()"}, nil
	}})
}

// Reorder removes the query's order, so an OrderBy after it starts a new
// one:
//
//	newest := db.Table("posts").Latest("created_at")
//	byTitle := newest.Reorder().OrderBy("title")
func (q *Query) Reorder() *Query {
	c := q.clone()
	c.orders = nil

	return c
}

// OrderBySub sorts the rows by a subquery's value, which reads one column
// of one row, smallest first.
func (q *Query) OrderBySub(sub *Query) *Query {
	return q.orderBySub(sub, false)
}

// OrderBySubDesc sorts the rows by a subquery's value, largest first, such
// as each user's most recent login, newest first:
//
//	lastLogin := db.Table("logins").SelectRaw("max(created_at)").WhereColumn("logins.user_id", "=", "users.id")
//	err := db.Table("users").OrderBySubDesc(lastLogin).Get(ctx, &users)
func (q *Query) OrderBySubDesc(sub *Query) *Query {
	return q.orderBySub(sub, true)
}

func (q *Query) orderBySub(sub *Query, desc bool) *Query {
	direction := " asc"
	if desc {
		direction = " desc"
	}

	return q.order(order{desc: desc, sql: func(conn *DB) (Expr, error) {
		sql, args, err := sub.compileSelect(conn)
		return Expr{SQL: "(" + sql + ")" + direction, Args: args}, err
	}})
}

// OrderByRaw sorts the rows by raw SQL.
func (q *Query) OrderByRaw(sql string, args ...any) *Query {
	return q.order(order{sql: fixed(sql, args...)})
}

// Latest sorts the rows by the column, newest first.
func (q *Query) Latest(column string) *Query {
	return q.OrderByDesc(column)
}

// Oldest sorts the rows by the column, oldest first.
func (q *Query) Oldest(column string) *Query {
	return q.OrderBy(column)
}

func (q *Query) order(o order) *Query {
	c := q.clone()
	c.orders = append(c.orders, o)

	return c
}

// Limit reads at most n rows. Zero or less reads none.
func (q *Query) Limit(n int) *Query {
	c := q.clone()
	n = max(n, 0)
	c.limit = &n

	return c
}

// Offset skips the first n rows.
func (q *Query) Offset(n int) *Query {
	c := q.clone()
	c.offset = n

	return c
}

// ForPage reads page number page of perPage rows, counting pages from 1,
// so ForPage(3, 15) is Limit(15).Offset(30). A page below 1 is page 1.
func (q *Query) ForPage(page, perPage int) *Query {
	return q.Offset((max(page, 1) - 1) * max(perPage, 0)).Limit(perPage)
}

// LimitPer applies Limit and Offset to each group of rows with the same
// value in column, rather than to all the rows together, so this reads the
// three newest comments of each post:
//
//	db.Table("comments").WhereIn("post_id", ids).Latest("id").Limit(3).LimitPer("post_id")
//
// Each group's rows follow the query's order.
func (q *Query) LimitPer(column string) *Query {
	c := q.clone()
	c.limitPer = column

	return c
}

// LockForUpdate locks the rows it reads until the transaction ends, so no
// other transaction changes or locks them. It does nothing on SQLite, which
// lets one transaction write at a time.
func (q *Query) LockForUpdate() *Query {
	c := q.clone()
	c.lock = "update"

	return c
}

// SharedLock stops other transactions from changing the rows it reads
// until the transaction ends. It does nothing on SQLite.
func (q *Query) SharedLock() *Query {
	c := q.clone()
	c.lock = "share"

	return c
}

// SkipLocked leaves out the rows that another transaction has locked,
// instead of waiting for them, so several workers can each claim different
// rows, as a job queue does:
//
//	err := db.Table("exports").WhereNull("started_at").OrderBy("id").SkipLocked().First(ctx, &export)
//
// It applies to the query's lock, and locks for update when the query has
// none. It does nothing on SQLite.
func (q *Query) SkipLocked() *Query {
	return q.waiting("skip locked")
}

// NoWait fails the query at once, with a [LockTimeout] failure, when
// another transaction has locked a row it reads, instead of waiting. It
// applies to the query's lock, and locks for update when the query has
// none. It does nothing on SQLite.
func (q *Query) NoWait() *Query {
	return q.waiting("nowait")
}

func (q *Query) waiting(wait string) *Query {
	c := q.clone()
	c.wait = wait
	if c.lock == "" {
		c.lock = "update"
	}

	return c
}

// Union adds the rows of another query that the query doesn't already
// have, so each row appears once. The queries must read the same number of
// columns. The query's order, limit, and offset apply to all the rows:
//
//	unnamed := db.Table("users").WhereNull("first_name")
//	err := db.Table("users").WhereNull("last_name").Union(unnamed).OrderBy("id").Get(ctx, &users)
func (q *Query) Union(other *Query) *Query {
	return q.union(other, false)
}

// UnionAll adds the rows of another query, keeping the rows both have, as
// [Query.Union] does without removing duplicates.
func (q *Query) UnionAll(other *Query) *Query {
	return q.union(other, true)
}

func (q *Query) union(other *Query, all bool) *Query {
	c := q.clone()
	c.unions = append(c.unions, union{query: other, all: all})

	return c
}

// When applies fn when condition is true, for a clause that depends on
// input:
//
//	q = q.When(search != "", func(q *db.Query) *db.Query {
//		return q.Where("title", "like", "%"+search+"%")
//	})
func (q *Query) When(condition bool, fn func(q *Query) *Query) *Query {
	if !condition {
		return q
	}

	return fn(q)
}
