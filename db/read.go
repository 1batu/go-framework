package db

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"reflect"
	"slices"
	"strings"
)

// ToSQL returns the select statement the query runs, written for the
// connection's database, and the values bound to it.
func (q *Query) ToSQL() (string, []any, error) {
	sql, args, err := q.compileSelect()

	return q.db.rebind(sql), args, err
}

// compileSelect writes the select statement with ? placeholders.
func (q *Query) compileSelect() (string, []any, error) {
	if q.err != nil {
		return "", nil, q.err
	}
	if len(q.unions) > 0 {
		return q.compileUnion()
	}
	if q.limitPer != "" && (q.limit != nil || q.offset > 0) {
		return q.compileLimitPer()
	}

	sql, args := q.compileBody()
	var sb strings.Builder
	sb.WriteString(sql)
	sb.WriteString(q.orderSQL(&args))
	sb.WriteString(q.limitSQL())
	sb.WriteString(q.lockSQL())

	return sb.String(), args, nil
}

// compileUnion writes the query and the queries it adds with Union, each
// in parentheses, then the query's order and limit, which apply to every
// row. SQLite refuses a union of parenthesized queries, so it selects from
// each as a subquery.
func (q *Query) compileUnion() (string, []any, error) {
	if q.lock != "" || q.limitPer != "" {
		return "", nil, errors.New("db: a query with a union can't lock its rows or use LimitPer")
	}
	open := "("
	if q.db.dialect == SQLite {
		open = "select * from ("
	}

	first, args := q.compileBody()
	sql := open + first + ")"
	for _, u := range q.unions {
		member, memberArgs, err := u.query.compileSelect()
		if err != nil {
			return "", nil, err
		}
		if u.all {
			sql += " union all "
		} else {
			sql += " union "
		}
		sql += open + member + ")"
		args = append(args, memberArgs...)
	}
	sql += q.orderSQL(&args) + q.limitSQL()

	return sql, args, nil
}

// orderSQL returns the order by clause, and adds its values to args.
func (q *Query) orderSQL(args *[]any) string {
	var sb strings.Builder
	for i, order := range q.orders {
		if i == 0 {
			sb.WriteString(" order by ")
		} else {
			sb.WriteString(", ")
		}
		sb.WriteString(order.SQL)
		*args = append(*args, order.Args...)
	}

	return sb.String()
}

// compileBody writes the select statement up to its having clause.
func (q *Query) compileBody() (string, []any) {
	var sb strings.Builder
	var args []any
	sb.WriteString("select ")
	if q.distinct {
		sb.WriteString("distinct ")
	}
	if len(q.columns) == 0 {
		sb.WriteString("*")
	}
	for i, column := range q.columns {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(column.SQL)
		args = append(args, column.Args...)
	}
	sb.WriteString(" from " + q.db.quote(q.table))

	for _, join := range q.joins {
		sb.WriteString(" " + join.SQL)
		args = append(args, join.Args...)
	}
	if len(q.wheres) > 0 {
		sql, whereArgs := q.conditionSQL(q.wheres)
		sb.WriteString(" where " + sql)
		args = append(args, whereArgs...)
	}
	for i, group := range q.groups {
		if i == 0 {
			sb.WriteString(" group by ")
		} else {
			sb.WriteString(", ")
		}
		sb.WriteString(group.SQL)
	}
	if len(q.havings) > 0 {
		sql, havingArgs := q.conditionSQL(q.havings)
		sb.WriteString(" having " + sql)
		args = append(args, havingArgs...)
	}

	return sb.String(), args
}

// compileLimitPer numbers each group's rows in the query's order, and keeps
// the rows whose numbers fall in the limit and offset.
func (q *Query) compileLimitPer() (string, []any, error) {
	partition, err := q.db.dialect.column(q.limitPer)
	if err != nil {
		return "", nil, err
	}
	over := "partition by " + partition
	var orderArgs []any
	for i, order := range q.orders {
		if i == 0 {
			over += " order by "
		} else {
			over += ", "
		}
		over += order.SQL
		orderArgs = append(orderArgs, order.Args...)
	}

	// The outer select names the query's columns, so a read of one column,
	// such as Pluck's, doesn't read laravel_row too. Whole tables and raw
	// expressions can't be named, so their rows have it.
	outer := []string{}
	for _, column := range q.columns {
		name := column.SQL
		if _, alias, ok := cutAlias(name); ok {
			name = alias
		} else if i := strings.LastIndex(name, "."); i >= 0 {
			name = name[i+1:]
		}
		if name == "*" || strings.ContainsAny(name, "( ") {
			outer = []string{}
			break
		}
		outer = append(outer, name)
	}
	if len(outer) == 0 {
		outer = []string{"*"}
	}

	inner := q.clone()
	inner.limitPer, inner.limit, inner.offset, inner.orders, inner.lock, inner.wait = "", nil, 0, nil, "", ""
	if len(inner.columns) == 0 {
		table := q.table
		if _, alias, ok := cutAlias(table); ok {
			table = alias
		}
		inner.columns = []Expr{{SQL: q.db.quote(table) + ".*"}}
	}
	inner.columns = append(inner.columns, Expr{SQL: "row_number() over (" + over + ") as laravel_row", Args: orderArgs})
	sql, args, err := inner.compileSelect()

	var rows []string
	if q.offset > 0 {
		rows = append(rows, fmt.Sprintf("laravel_row > %d", q.offset))
	}
	if q.limit != nil {
		rows = append(rows, fmt.Sprintf("laravel_row <= %d", q.offset+*q.limit))
	}

	return "select " + strings.Join(outer, ", ") + " from (" + sql + ") as laravel_table where " + strings.Join(rows, " and ") + " order by laravel_row", args, err
}

func (q *Query) conditionSQL(conditions []condition) (string, []any) {
	var sb strings.Builder
	var args []any
	for i, c := range conditions {
		if i > 0 {
			sb.WriteString(" " + c.boolean + " ")
		}
		sb.WriteString(c.SQL)
		args = append(args, c.Args...)
	}

	return sb.String(), args
}

func (q *Query) limitSQL() string {
	switch {
	case q.limit != nil && q.offset > 0:
		return fmt.Sprintf(" limit %d offset %d", *q.limit, q.offset)
	case q.limit != nil:
		return fmt.Sprintf(" limit %d", *q.limit)
	case q.offset > 0 && q.db.dialect == SQLite:
		return fmt.Sprintf(" limit -1 offset %d", q.offset)
	case q.offset > 0 && (q.db.dialect == MySQL || q.db.dialect == MariaDB):
		return fmt.Sprintf(" limit 18446744073709551615 offset %d", q.offset)
	case q.offset > 0:
		return fmt.Sprintf(" offset %d", q.offset)
	}

	return ""
}

func (q *Query) lockSQL() string {
	lock := " for share"
	switch {
	case q.lock == "" || q.db.dialect == SQLite:
		return ""
	case q.lock == "update":
		lock = " for update"
	case q.db.dialect == MariaDB:
		lock = " lock in share mode"
	}
	if q.wait != "" {
		lock += " " + q.wait
	}

	return lock
}

// source returns where the query's rows come from. A query reads every
// column when it names none, or only whole tables, as in posts.*.
func (q *Query) source() source {
	every := !slices.ContainsFunc(q.columns, func(column Expr) bool {
		return column.SQL != "*" && !strings.HasSuffix(column.SQL, ".*")
	})

	return source{table: q.table, everyColumn: every}
}

func (q *Query) query(ctx context.Context) (*rows, error) {
	sql, args, err := q.ToSQL()
	if err != nil {
		return nil, err
	}

	return q.db.rows(ctx, sql, args...)
}

// Get scans every row into dst, which points to a slice of structs or of
// single values.
func (q *Query) Get(ctx context.Context, dst any) error {
	rows, err := q.query(ctx)
	if err != nil {
		return err
	}

	return scanAll(rows, dst, q.source())
}

// First scans the first row into dst, which points to a struct or a single
// value. No row is a [*NotFoundError], which responds with a 404.
func (q *Query) First(ctx context.Context, dst any) error {
	rows, err := q.Limit(1).query(ctx)
	if err != nil {
		return err
	}

	return scanOne(rows, dst, q.source())
}

// Find scans the row whose id column is id into dst.
func (q *Query) Find(ctx context.Context, dst any, id any) error {
	return q.grouped().Where(q.qualify("id"), "=", id).First(ctx, dst)
}

// grouped returns q with its conditions in parentheses, so a condition
// added after them applies to every row they match, even when they use or.
func (q *Query) grouped() *Query {
	if len(q.wheres) == 0 {
		return q
	}
	c := q.clone()
	sql, args := q.conditionSQL(q.wheres)
	c.wheres = []condition{{"and", Expr{"(" + sql + ")", args}}}

	return c
}

// qualify prefixes a column with the table, or its alias, when the query
// joins other tables.
func (q *Query) qualify(column string) string {
	if len(q.joins) == 0 {
		return column
	}
	if _, alias, ok := cutAlias(q.table); ok {
		return alias + "." + column
	}

	return q.table + "." + column
}

// Sole scans the only matching row into dst. No row is a [*NotFoundError],
// and more than one is a [*MultipleRowsError].
func (q *Query) Sole(ctx context.Context, dst any) error {
	target := reflect.ValueOf(dst)
	if target.Kind() != reflect.Pointer {
		panic(fmt.Sprintf("db: Sole needs a pointer, but it was given %T", dst))
	}

	rows := reflect.New(reflect.SliceOf(target.Elem().Type()))
	if err := q.Limit(2).Get(ctx, rows.Interface()); err != nil {
		return err
	}
	switch rows.Elem().Len() {
	case 0:
		return &NotFoundError{Table: q.table}
	case 1:
		target.Elem().Set(rows.Elem().Index(0))
		return nil
	}

	return &MultipleRowsError{Table: q.table}
}

// Value scans one column of the first row into dst. No row is a
// [*NotFoundError]. Pass a pointer to a pointer for a column that may be
// null.
func (q *Query) Value(ctx context.Context, column string, dst any) error {
	c := q.clone()
	c.columns = nil

	return c.Select(column).First(ctx, dst)
}

// Pluck scans one column of every row into dst, a pointer to a slice.
func (q *Query) Pluck(ctx context.Context, column string, dst any) error {
	c := q.clone()
	c.columns = nil

	return c.Select(column).Get(ctx, dst)
}

// Exists reports whether any row matches.
func (q *Query) Exists(ctx context.Context) (bool, error) {
	c := q.clone()
	c.columns, c.orders = []Expr{{SQL: "1"}}, nil
	sql, args, err := c.Limit(1).ToSQL()
	if len(q.unions) > 0 {
		var inner string
		inner, args, err = q.compileSelect()
		sql = q.db.rebind("select 1 from (" + inner + ") as laravel_union limit 1")
	}
	if err != nil {
		return false, err
	}

	rows, err := q.db.rows(ctx, sql, args...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	exists := rows.Next()

	return exists, rows.Err()
}

// Count returns how many rows match. A query that groups, limits, or reads
// distinct rows counts the rows it would return, so Count on a grouped query
// returns the number of groups.
func (q *Query) Count(ctx context.Context) (int, error) {
	var count int
	err := q.aggregate(ctx, "count(*)", "", &count)

	return count, err
}

// CountDistinct returns how many different values the column holds in
// the matching rows, leaving out null:
//
//	buyers, err := conn.Table("orders").CountDistinct(ctx, "user_id")
func (q *Query) CountDistinct(ctx context.Context, column string) (int, error) {
	var count int
	err := q.aggregate(ctx, "count(distinct %s)", column, &count)

	return count, err
}

// Sum scans the sum of the column into dst. With no matching rows the sum
// is 0.
func (q *Query) Sum(ctx context.Context, column string, dst any) error {
	return q.aggregate(ctx, "coalesce(sum(%s), 0)", column, dst)
}

// Avg scans the average of the column into dst. Pass a pointer to a pointer,
// such as **float64, when no row may match, which averages to null.
func (q *Query) Avg(ctx context.Context, column string, dst any) error {
	return q.aggregate(ctx, "avg(%s)", column, dst)
}

// Min scans the column's smallest value into dst. Pass a pointer to a
// pointer when no row may match.
func (q *Query) Min(ctx context.Context, column string, dst any) error {
	return q.aggregate(ctx, "min(%s)", column, dst)
}

// Max scans the column's largest value into dst. Pass a pointer to a
// pointer when no row may match.
func (q *Query) Max(ctx context.Context, column string, dst any) error {
	return q.aggregate(ctx, "max(%s)", column, dst)
}

// aggregate runs the function that format writes, with column in place of
// its %s, over the matching rows. A query that groups, reads distinct rows,
// limits them, or has a union is aggregated as a subquery.
func (q *Query) aggregate(ctx context.Context, format, column string, dst any) error {
	c := q.clone()
	c.orders = nil

	fn := format
	if column != "" {
		sql, err := q.db.dialect.column(column)
		if err != nil {
			return err
		}
		fn = fmt.Sprintf(format, sql)
	}

	var sql string
	var args []any
	var err error
	if len(q.groups) > 0 || q.distinct || q.limit != nil || q.offset > 0 || len(q.unions) > 0 {
		c.orders = q.orders
		inner, innerArgs, innerErr := c.compileSelect()
		sql, args, err = "select "+fn+" from ("+inner+") as laravel_aggregate", innerArgs, innerErr
		if fn == "count(*)" {
			sql = "select count(*) from (" + inner + ") as laravel_aggregate"
		}
	} else {
		c.columns = []Expr{{SQL: fn}}
		sql, args, err = c.compileSelect()
	}
	if err != nil {
		return err
	}

	rows, err := q.db.rows(ctx, q.db.rebind(sql), args...)
	if err != nil {
		return err
	}

	return scanOne(rows, dst, source{table: q.table})
}

// ChunkByID reads the matching rows in pages of size, ordered by the
// integer column key. Each page starts after the last key of the page
// before, so the loop may change or delete the rows it reads:
//
//	inactive := conn.Table("users").Where("active", "=", false)
//	for users, err := range inactive.ChunkByID[User](ctx, 100, "id") {
//		if err != nil {
//			return err
//		}
//		// ...
//	}
//
// The query must read the key column. The pages are ordered by the key in
// place of any order the query has. Reading stops when the loop ends, so a
// break or return runs no more queries.
func (q *Query) ChunkByID[T any](ctx context.Context, size int, key string) iter.Seq2[[]T, error] {
	return q.ChunkByIDFunc(ctx, size, key, getRows[T])
}

// ChunkByIDFunc reads pages as [Query.ChunkByID] does, with get reading
// each page's rows from the query for the page.
func (q *Query) ChunkByIDFunc[T any](ctx context.Context, size int, key string, get func(context.Context, *Query) ([]T, error)) iter.Seq2[[]T, error] {
	return func(yield func([]T, error) bool) {
		base := q.grouped()
		var last any
		for {
			page := base.clone()
			page.orders = nil
			page = page.Limit(size).OrderBy(q.qualify(key))
			if last != nil {
				page = page.Where(q.qualify(key), ">", last)
			}

			rows, err := get(ctx, page)
			if err != nil {
				yield(nil, err)
				return
			}
			if len(rows) == 0 {
				return
			}

			next, err := keyOf(rows[len(rows)-1], key)
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(rows, nil) || len(rows) < size {
				return
			}
			last = next
		}
	}
}

// LazyByID reads the rows a page at a time, as [Query.ChunkByID] does, and
// yields them one at a time.
func (q *Query) LazyByID[T any](ctx context.Context, size int, key string) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for rows, err := range q.ChunkByID[T](ctx, size, key) {
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			for _, row := range rows {
				if !yield(row, nil) {
					return
				}
			}
		}
	}
}

// keyOf returns the value of row's key column.
func keyOf(row any, key string) (any, error) {
	v := reflect.ValueOf(row)
	if v.Kind() != reflect.Struct {
		return row, nil
	}

	column := key
	if i := strings.LastIndex(column, "."); i >= 0 {
		column = column[i+1:]
	}
	for _, f := range Fields(v.Type()) {
		if f.Column == column {
			return v.FieldByIndex(f.Index).Interface(), nil
		}
	}

	return nil, fmt.Errorf("db: chunking by %s needs a field for that column, but %s has none", key, v.Type())
}
