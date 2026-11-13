package db

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Insert inserts rows. Every row must have the same columns. Each value is
// one bound parameter, and a statement may bind at most 65,535 on PostgreSQL
// and MySQL and 32,766 on SQLite, so split a larger insert into several calls.
func (q *Query) Insert(ctx context.Context, rows ...Values) error {
	_, err := q.insert(ctx, "insert into", "", rows)

	return err
}

// InsertOrIgnore inserts rows, skipping the ones that would break a unique
// index, and returns how many it inserted.
func (q *Query) InsertOrIgnore(ctx context.Context, rows ...Values) (int64, error) {
	conn := q.conn(ctx)
	switch conn.dialect {
	case MySQL, MariaDB:
		return q.insert(ctx, "insert ignore into", "", rows)
	case SQLite:
		return q.insert(ctx, "insert or ignore into", "", rows)
	}

	return q.insert(ctx, "insert into", " on conflict do nothing", rows)
}

// InsertGetID inserts a row and returns its integer id column. On MySQL and
// MariaDB, id must be the table's auto-increment column.
func (q *Query) InsertGetID(ctx context.Context, values Values) (int64, error) {
	conn := q.conn(ctx)
	sql, args, err := q.insertSQL(conn, "insert into", []Values{values})
	if err != nil {
		return 0, err
	}

	if conn.dialect == Postgres {
		var id int64
		err := conn.QueryRowContext(ctx, conn.rebind(sql+" returning "+conn.quote("id")), args...).Scan(&id)
		if err != nil {
			err = conn.wrap(sql, err)
		}
		return id, err
	}

	result, err := conn.ExecContext(ctx, conn.rebind(sql), args...)
	if err != nil {
		return 0, err
	}

	return result.LastInsertId()
}

// Upsert inserts rows, and updates the rows that already exist instead.
// unique names the columns that identify a row, which need a unique index,
// and update names the columns to update from the incoming row. Nil update
// updates every column that isn't in unique, and an empty update leaves the
// rows that exist as they are. It returns the rows affected as the database
// counts them, which on MySQL and MariaDB is two for each row it updates.
func (q *Query) Upsert(ctx context.Context, rows []Values, unique, update []string) (int64, error) {
	conn := q.conn(ctx)
	if len(rows) == 0 {
		return 0, nil
	}
	sql, args, err := q.insertSQL(conn, "insert into", rows)
	if err != nil {
		return 0, err
	}
	columns := slices.Sorted(maps.Keys(rows[0]))
	if update == nil {
		for _, column := range columns {
			if !slices.Contains(unique, column) {
				update = append(update, column)
			}
		}
	}

	sets := make([]string, len(update))
	switch {
	case len(update) == 0 && (conn.dialect == MySQL || conn.dialect == MariaDB):
		// MySQL can't do nothing on a duplicate, but setting a column to
		// itself changes nothing.
		noop := conn.quote(columns[0])
		sql += " on duplicate key update " + noop + " = " + noop
	case len(update) == 0:
		sql += " on conflict (" + conn.quoteAll(unique) + ") do nothing"
	case conn.dialect == MySQL:
		for i, column := range update {
			sets[i] = conn.quote(column) + " = " + conn.quote("laravel_upsert."+column)
		}
		sql += " as " + conn.quote("laravel_upsert") + " on duplicate key update " + strings.Join(sets, ", ")
	case conn.dialect == MariaDB:
		for i, column := range update {
			sets[i] = conn.quote(column) + " = values(" + conn.quote(column) + ")"
		}
		sql += " on duplicate key update " + strings.Join(sets, ", ")
	default:
		for i, column := range update {
			sets[i] = conn.quote(column) + " = " + conn.quote("excluded."+column)
		}
		sql += " on conflict (" + conn.quoteAll(unique) + ") do update set " + strings.Join(sets, ", ")
	}

	result, err := conn.ExecContext(ctx, conn.rebind(sql), args...)
	if err != nil {
		return 0, err
	}

	return result.RowsAffected()
}

func (q *Query) insert(ctx context.Context, verb, suffix string, rows []Values) (int64, error) {
	conn := q.conn(ctx)
	if len(rows) == 0 {
		return 0, nil
	}
	sql, args, err := q.insertSQL(conn, verb, rows)
	if err != nil {
		return 0, err
	}

	result, err := conn.ExecContext(ctx, conn.rebind(sql+suffix), args...)
	if err != nil {
		return 0, err
	}

	return result.RowsAffected()
}

func (q *Query) insertSQL(conn *DB, verb string, rows []Values) (string, []any, error) {
	if q.err != nil {
		return "", nil, q.err
	}
	columns := slices.Sorted(maps.Keys(rows[0]))
	if len(columns) == 0 {
		return "", nil, errors.New("db: an insert needs at least one column")
	}

	var tuples []string
	var args []any
	for i, row := range rows {
		if len(row) != len(columns) {
			return "", nil, fmt.Errorf("db: every inserted row needs the same columns, but row %d has %d and row 0 has %d", i, len(row), len(columns))
		}
		marks := make([]string, len(columns))
		for j, column := range columns {
			value, ok := row[column]
			if !ok {
				return "", nil, fmt.Errorf("db: every inserted row needs the same columns, but row %d has no %s", i, column)
			}
			operand, err := conn.operand(value)
			if err != nil {
				return "", nil, err
			}
			marks[j] = operand.SQL
			args = append(args, operand.Args...)
		}
		tuples = append(tuples, "("+strings.Join(marks, ", ")+")")
	}

	sql := verb + " " + conn.quote(q.table) + " (" + conn.quoteAll(columns) + ") values " + strings.Join(tuples, ", ")

	return sql, args, nil
}

// InsertUsing inserts the rows another query reads, into the columns,
// in the order the query selects them, and returns how many it inserted:
//
//	inactive := db.Table("users").Select("id", "email").Where("active", "=", false)
//	n, err := db.Table("archived_users").InsertUsing(ctx, []string{"user_id", "email"}, inactive)
func (q *Query) InsertUsing(ctx context.Context, columns []string, query *Query) (int64, error) {
	conn := q.conn(ctx)
	if q.err != nil {
		return 0, q.err
	}
	sql, args, err := query.compileSelect(conn)
	if err != nil {
		return 0, err
	}

	result, err := conn.ExecContext(ctx, conn.rebind("insert into "+conn.quote(q.table)+" ("+conn.quoteAll(columns)+") "+sql), args...)
	if err != nil {
		return 0, err
	}

	return result.RowsAffected()
}

// Update sets the columns of every matching row and returns how many rows
// matched, including rows that already held the values. A value may be an
// [Expr], such as db.Raw("votes + 1").
//
// A column with a JSON path, such as "options->language", sets that key
// of the column's document and keeps its other keys. Values are written as
// JSON, so a number stays a number.
func (q *Query) Update(ctx context.Context, values Values) (int64, error) {
	conn := q.conn(ctx)
	if len(values) == 0 {
		return 0, nil
	}

	// Writes to the keys of one JSON column set the column once.
	writes := map[string][]jsonWrite{}
	paths := map[string]jsonPath{}
	for column, value := range values {
		if !strings.Contains(column, "->") {
			continue
		}
		path, err := parseColumn(column)
		if err != nil {
			return 0, err
		}
		paths[column] = path
		writes[path.column] = append(writes[path.column], jsonWrite{path.steps, value})
	}
	for _, w := range writes {
		slices.SortFunc(w, func(a, b jsonWrite) int { return strings.Compare(pathLiteral(a.steps), pathLiteral(b.steps)) })
	}

	var sets []string
	var args []any
	for _, column := range slices.Sorted(maps.Keys(values)) {
		sql, more, err := "", []any(nil), error(nil)
		if path, ok := paths[column]; ok {
			if writes[path.column] == nil {
				continue
			}
			sql, more, err = conn.dialect.jsonAssignment(path.column, writes[path.column])
			writes[path.column] = nil
		} else {
			var operand Expr
			operand, err = conn.operand(values[column])
			sql, more = conn.quote(column)+" = "+operand.SQL, operand.Args
		}
		if err != nil {
			return 0, err
		}
		sets = append(sets, sql)
		args = append(args, more...)
	}

	return q.write(ctx, conn, "update "+conn.quote(q.table)+" set "+strings.Join(sets, ", "), args)
}

// Increment adds by to the column of every matching row, in the database,
// so two requests that increment at once don't overwrite each other. It
// returns how many rows matched.
func (q *Query) Increment(ctx context.Context, column string, by int64) (int64, error) {
	conn := q.conn(ctx)
	return q.On(conn).Update(ctx, Values{column: Raw(conn.quote(column)+" + ?", by)})
}

// Decrement subtracts by from the column of every matching row.
func (q *Query) Decrement(ctx context.Context, column string, by int64) (int64, error) {
	conn := q.conn(ctx)
	return q.On(conn).Update(ctx, Values{column: Raw(conn.quote(column)+" - ?", by)})
}

// Delete deletes every matching row and returns how many it deleted.
func (q *Query) Delete(ctx context.Context) (int64, error) {
	conn := q.conn(ctx)
	return q.write(ctx, conn, "delete from "+conn.quote(q.table), nil)
}

// Truncate deletes every row of the table and resets its auto-increment
// counter.
func (q *Query) Truncate(ctx context.Context) error {
	conn := q.conn(ctx)
	var err error
	switch conn.dialect {
	case Postgres:
		_, err = conn.ExecContext(ctx, "truncate table "+conn.quote(q.table)+" restart identity")
	case SQLite:
		_, err = conn.ExecContext(ctx, "delete from "+conn.quote(q.table))
		if err == nil {
			// sqlite_sequence exists only once a table has an autoincrement
			// column, so its absence isn't an error.
			_, _ = conn.ExecContext(ctx, "delete from sqlite_sequence where name = ?", q.table)
		}
	default:
		_, err = conn.ExecContext(ctx, "truncate table "+conn.quote(q.table))
	}

	return err
}

func (q *Query) write(ctx context.Context, conn *DB, statement string, args []any) (int64, error) {
	switch {
	case q.err != nil:
		return 0, q.err
	case len(q.joins) > 0 || len(q.groups) > 0 || len(q.havings) > 0 || len(q.orders) > 0 || q.limit != nil || q.offset > 0:
		return 0, errors.New("db: an update or delete can't have joins, groups, an order, or a limit: filter by a subquery instead, such as WhereIn(\"id\", subquery)")
	}

	if len(q.wheres) > 0 {
		sql, whereArgs, err := conditionSQL(conn, q.wheres)
		if err != nil {
			return 0, err
		}
		statement += " where " + sql
		args = append(args, whereArgs...)
	}

	result, err := conn.ExecContext(ctx, conn.rebind(statement), args...)
	if err != nil {
		return 0, err
	}

	return result.RowsAffected()
}
