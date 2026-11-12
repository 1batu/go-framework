package db

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
)

// A Query is a query on one table, which [DB.Table] starts. Its clause
// methods return a new query, so a query can be kept, extended, and run more
// than once:
//
//	active := conn.Table("users").Where("active", "=", true)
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
	db       *DB
	table    string
	distinct bool
	columns  []Expr
	joins    []Expr
	wheres   []condition
	groups   []Expr
	havings  []condition
	orders   []order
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

type condition struct {
	boolean string
	Expr
}

// An order sorts the rows by its SQL. For cursor pagination, column and
// desc name what an OrderBy sorts by. A raw order has no column.
type order struct {
	column string
	desc   bool
	Expr
}

// An Expr is a piece of raw SQL and the values bound to its ? placeholders.
// Write ?? for a literal question mark.
type Expr struct {
	SQL  string
	Args []any
}

// Raw returns raw SQL to use as a column, a condition, or a value:
//
//	conn.Table("posts").Update(ctx, db.Values{"views": db.Raw("views + ?", 1)})
func Raw(sql string, args ...any) Expr {
	return Expr{SQL: sql, Args: args}
}

// Values are a row's columns and their values, for inserts and updates. A
// value may be an [Expr].
type Values map[string]any

// Table starts a query on the named table, which may have an alias, as in
// "users as u".
func (d *DB) Table(name string) *Query {
	return &Query{db: d, table: name}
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
		sql, err := q.db.dialect.column(column)
		if err != nil {
			return q.fail(err)
		}
		c.columns = append(c.columns, Expr{SQL: sql})
	}

	return c
}

// SelectRaw adds a raw column, such as "count(*) as total".
func (q *Query) SelectRaw(sql string, args ...any) *Query {
	c := q.clone()
	c.columns = append(c.columns, Raw(sql, args...))

	return c
}

// Distinct reads each distinct row once.
func (q *Query) Distinct() *Query {
	c := q.clone()
	c.distinct = true

	return c
}

// Join adds an inner join, such as Join("posts", "posts.user_id", "=",
// "users.id").
func (q *Query) Join(table, first, operator, second string) *Query {
	return q.join("inner join", table, first, operator, second)
}

// LeftJoin adds a left join.
func (q *Query) LeftJoin(table, first, operator, second string) *Query {
	return q.join("left join", table, first, operator, second)
}

func (q *Query) join(kind, table, first, operator, second string) *Query {
	op, err := checkOperator(operator)
	if err != nil {
		return q.fail(err)
	}
	c := q.clone()
	c.joins = append(c.joins, Expr{SQL: kind + " " + q.db.quote(table) + " on " + q.db.quote(first) + " " + op + " " + q.db.quote(second)})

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
	left, bind, err := q.db.dialect.compared(column, value)
	if err != nil {
		return q.fail(err)
	}
	if value == nil {
		switch op {
		case "=":
			return q.add(boolean, left+" is null")
		case "<>", "!=":
			return q.add(boolean, left+" is not null")
		}
	}

	operand, err := q.operand(bind(value))
	if err != nil {
		return q.fail(err)
	}

	return q.add(boolean, left+" "+op+" "+operand.SQL, operand.Args...)
}

// operand returns the SQL for a value: a placeholder, a raw expression, a
// subquery, or a vector.
func (q *Query) operand(value any) (Expr, error) {
	switch v := value.(type) {
	case Expr:
		return v, nil
	case *Query:
		sql, args, err := v.compileSelect()
		return Expr{SQL: "(" + sql + ")", Args: args}, err
	case Vector:
		return vectorValue(q.db.dialect, v)
	}

	return Expr{SQL: "?", Args: []any{value}}, nil
}

func (q *Query) add(boolean, sql string, args ...any) *Query {
	c := q.clone()
	c.wheres = append(c.wheres, condition{boolean, Expr{sql, args}})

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
	inner := group(&Query{db: q.db, table: q.table})
	if inner.err != nil {
		return q.fail(inner.err)
	}
	if len(inner.wheres) == 0 {
		return q
	}
	sql, args := inner.conditionSQL(inner.wheres)

	return q.add(boolean, "("+sql+")", args...)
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
		left, err := q.db.dialect.column(column)
		if err != nil {
			return q.fail(err)
		}
		operand, err := q.operand(sub)
		if err != nil {
			return q.fail(err)
		}
		return q.add("and", left+" "+operator+" "+operand.SQL, operand.Args...)
	}

	list := reflect.ValueOf(values)
	if list.Kind() != reflect.Slice && list.Kind() != reflect.Array {
		return q.fail(fmt.Errorf("db: WhereIn needs a slice or a subquery, but it was given %T", values))
	}
	if list.Len() == 0 {
		if operator == "in" {
			return q.add("and", "0 = 1")
		}
		return q.add("and", "1 = 1")
	}

	args := make([]any, list.Len())
	for i := range args {
		args[i] = list.Index(i).Interface()
	}
	left, bind, err := q.db.dialect.compared(column, args...)
	if err != nil {
		return q.fail(err)
	}
	for i, arg := range args {
		args[i] = bind(arg)
	}

	return q.add("and", left+" "+operator+" ("+placeholders(len(args))+")", args...)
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
func (q *Query) addColumn(column, format string, args ...any) *Query {
	sql, err := q.db.dialect.column(column)
	if err != nil {
		return q.fail(err)
	}

	return q.add("and", fmt.Sprintf(format, sql), args...)
}

// WhereBetween adds a condition that the column is from low to high,
// inclusive.
func (q *Query) WhereBetween(column string, low, high any) *Query {
	left, bind, err := q.db.dialect.compared(column, low, high)
	if err != nil {
		return q.fail(err)
	}

	return q.add("and", left+" between ? and ?", bind(low), bind(high))
}

// WhereColumn compares two columns, such as WhereColumn("updated_at", ">",
// "created_at").
func (q *Query) WhereColumn(first, operator, second string) *Query {
	op, err := checkOperator(operator)
	if err != nil {
		return q.fail(err)
	}
	left, err := q.db.dialect.column(first)
	if err != nil {
		return q.fail(err)
	}
	right, err := q.db.dialect.column(second)
	if err != nil {
		return q.fail(err)
	}

	return q.add("and", left+" "+op+" "+right)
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
	sql, err := q.db.dialect.column(column)
	if err != nil {
		return q.fail(err)
	}
	operand, err := q.operand(value)
	if err != nil {
		return q.fail(err)
	}

	return q.add("and", q.db.dialect.part(p, sql)+" "+op+" "+operand.SQL, operand.Args...)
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
	return q.add("and", "("+sql+")", args...)
}

// OrWhereRaw adds a raw condition, joined with or.
func (q *Query) OrWhereRaw(sql string, args ...any) *Query {
	return q.add("or", "("+sql+")", args...)
}

// GroupBy groups the rows by the columns.
func (q *Query) GroupBy(columns ...string) *Query {
	c := q.clone()
	for _, column := range columns {
		sql, err := q.db.dialect.column(column)
		if err != nil {
			return q.fail(err)
		}
		c.groups = append(c.groups, Expr{SQL: sql})
	}

	return c
}

// HavingRaw adds a raw condition on the groups.
func (q *Query) HavingRaw(sql string, args ...any) *Query {
	c := q.clone()
	c.havings = append(c.havings, condition{"and", Raw("("+sql+")", args...)})

	return c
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
	sql, err := q.db.dialect.ordered(column)
	if err != nil {
		return q.fail(err)
	}
	direction := " asc"
	if desc {
		direction = " desc"
	}

	return q.order(order{column, desc, Expr{SQL: sql + direction}})
}

// OrderByRaw sorts the rows by raw SQL.
func (q *Query) OrderByRaw(sql string, args ...any) *Query {
	return q.order(order{Expr: Raw(sql, args...)})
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

// LimitPer applies Limit and Offset to each group of rows with the same
// value in column, rather than to all the rows together, so this reads the
// three newest comments of each post:
//
//	conn.Table("comments").WhereIn("post_id", ids).Latest("id").Limit(3).LimitPer("post_id")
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
//	err := tx.Table("exports").WhereNull("started_at").OrderBy("id").SkipLocked().First(ctx, &export)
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
//	unnamed := conn.Table("users").WhereNull("first_name")
//	err := conn.Table("users").WhereNull("last_name").Union(unnamed).OrderBy("id").Get(ctx, &users)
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
