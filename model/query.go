package model

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"reflect"

	"github.com/laravel/go-framework/db"
)

// A Builder is a query whose rows are models of type T. It has the clauses
// of a [db.Query], and like one, each method returns a new builder, so a
// builder can be kept and run more than once.
//
// The columns a clause names are checked against T's fields, and a column T
// doesn't have panics with the columns it does have. After a join, name the
// other table's columns with the table, as in users.name: a column without
// one is T's.
//
// A model query reads every column of T's table. To read some columns, or
// to group rows, start a query with [db.Table] instead.
//
// The query runs on the connection of the ctx that runs it, as db.From
// finds it, so it joins the transaction that ctx is in.
type Builder[T any] struct {
	schema *schema
	// conn is the connection from On, or nil for the connection of the
	// ctx that runs the query.
	conn    *db.DB
	query   *db.Query
	loading loading
}

// Query starts a query on T's table:
//
//	posts, err := model.Query[Post]().Where("votes", ">", 100).Get(ctx)
func Query[T any]() *Builder[T] {
	b := query[T]()
	if b.schema.join != nil {
		panic(fmt.Sprintf("model: %s holds a %s with its join row, so it's read through the relationship that joins them, with model.Related[%[1]s] or With", reflect.TypeFor[T](), b.schema.name))
	}

	return b
}

// query starts a query on T's table, which may be an element type's.
func query[T any]() *Builder[T] {
	s := schemaOf[T]()

	return &Builder[T]{schema: s, query: db.Table(s.table).Select(s.table + ".*")}
}

// On returns a copy of the builder that runs on conn, and loads
// relationships from it, rather than from the connection of the ctx that
// runs it, for code that holds a *db.DB, such as one from db.Open.
func (b *Builder[T]) On(conn *db.DB) *Builder[T] {
	c := *b
	c.conn = conn

	return &c
}

// context returns the context the builder's queries run with: ctx, on the
// connection from On when it has one.
func (b *Builder[T]) context(ctx context.Context) context.Context {
	if b.conn == nil {
		return ctx
	}

	return b.conn.Context(ctx)
}

func (b *Builder[T]) with(q *db.Query) *Builder[T] {
	c := *b
	c.query = q

	return &c
}

// Where adds a condition, such as Where("votes", ">", 100), as
// [db.Query.Where] does.
func (b *Builder[T]) Where(column, operator string, value any) *Builder[T] {
	return b.with(b.query.Where(b.schema.column(column), operator, value))
}

// OrWhere adds a condition joined to the ones before it with or.
func (b *Builder[T]) OrWhere(column, operator string, value any) *Builder[T] {
	return b.with(b.query.OrWhere(b.schema.column(column), operator, value))
}

// WhereGroup adds conditions in parentheses, joined to the ones before with
// and.
func (b *Builder[T]) WhereGroup(group func(*Builder[T]) *Builder[T]) *Builder[T] {
	return b.with(b.query.WhereGroup(b.inner(group)))
}

// OrWhereGroup adds conditions in parentheses, joined to the ones before
// with or.
func (b *Builder[T]) OrWhereGroup(group func(*Builder[T]) *Builder[T]) *Builder[T] {
	return b.with(b.query.OrWhereGroup(b.inner(group)))
}

func (b *Builder[T]) inner(group func(*Builder[T]) *Builder[T]) func(*db.Query) *db.Query {
	return func(q *db.Query) *db.Query {
		return group(b.with(q)).query
	}
}

// WhereIn adds a condition that the column's value is in values, a slice
// or a subquery. An empty slice matches no models.
func (b *Builder[T]) WhereIn(column string, values any) *Builder[T] {
	return b.with(b.query.WhereIn(b.schema.column(column), values))
}

// WhereNotIn adds a condition that the column's value isn't in values.
func (b *Builder[T]) WhereNotIn(column string, values any) *Builder[T] {
	return b.with(b.query.WhereNotIn(b.schema.column(column), values))
}

// WhereNull adds a condition that the column is null.
func (b *Builder[T]) WhereNull(column string) *Builder[T] {
	return b.with(b.query.WhereNull(b.schema.column(column)))
}

// WhereNotNull adds a condition that the column isn't null.
func (b *Builder[T]) WhereNotNull(column string) *Builder[T] {
	return b.with(b.query.WhereNotNull(b.schema.column(column)))
}

// WhereBetween adds a condition that the column is from low to high,
// inclusive.
func (b *Builder[T]) WhereBetween(column string, low, high any) *Builder[T] {
	return b.with(b.query.WhereBetween(b.schema.column(column), low, high))
}

// WhereColumn compares two columns, such as WhereColumn("updated_at", ">",
// "created_at").
func (b *Builder[T]) WhereColumn(first, operator, second string) *Builder[T] {
	return b.with(b.query.WhereColumn(b.schema.column(first), operator, b.schema.column(second)))
}

// WhereRaw adds a raw condition, joined with and. Its columns aren't
// checked.
func (b *Builder[T]) WhereRaw(sql string, args ...any) *Builder[T] {
	return b.with(b.query.WhereRaw(sql, args...))
}

// OrWhereRaw adds a raw condition, joined with or.
func (b *Builder[T]) OrWhereRaw(sql string, args ...any) *Builder[T] {
	return b.with(b.query.OrWhereRaw(sql, args...))
}

// Join adds an inner join, such as Join("users", "users.id", "=",
// "user_id"), to filter the models by another table's rows.
func (b *Builder[T]) Join(table, first, operator, second string) *Builder[T] {
	return b.with(b.query.Join(table, b.schema.column(first), operator, b.schema.column(second)))
}

// LeftJoin adds a left join.
func (b *Builder[T]) LeftJoin(table, first, operator, second string) *Builder[T] {
	return b.with(b.query.LeftJoin(table, b.schema.column(first), operator, b.schema.column(second)))
}

// OrderBy sorts the models by the column, smallest first. Each later
// OrderBy sorts the models the earlier ones leave tied.
func (b *Builder[T]) OrderBy(column string) *Builder[T] {
	return b.with(b.query.OrderBy(b.schema.column(column)))
}

// OrderByDesc sorts the models by the column, largest first.
func (b *Builder[T]) OrderByDesc(column string) *Builder[T] {
	return b.with(b.query.OrderByDesc(b.schema.column(column)))
}

// OrderByRaw sorts the models by raw SQL.
func (b *Builder[T]) OrderByRaw(sql string, args ...any) *Builder[T] {
	return b.with(b.query.OrderByRaw(sql, args...))
}

// Latest sorts the models by the column, newest first.
func (b *Builder[T]) Latest(column string) *Builder[T] {
	return b.OrderByDesc(column)
}

// Oldest sorts the models by the column, oldest first.
func (b *Builder[T]) Oldest(column string) *Builder[T] {
	return b.OrderBy(column)
}

// Limit reads at most n models.
func (b *Builder[T]) Limit(n int) *Builder[T] {
	return b.with(b.query.Limit(n))
}

// Offset skips the first n models.
func (b *Builder[T]) Offset(n int) *Builder[T] {
	return b.with(b.query.Offset(n))
}

// LockForUpdate locks the rows it reads until the transaction ends, as
// [db.Query.LockForUpdate] does.
func (b *Builder[T]) LockForUpdate() *Builder[T] {
	return b.with(b.query.LockForUpdate())
}

// SharedLock stops other transactions from changing the rows it reads
// until the transaction ends.
func (b *Builder[T]) SharedLock() *Builder[T] {
	return b.with(b.query.SharedLock())
}

// SkipLocked leaves out the rows that another transaction has locked, as
// [db.Query.SkipLocked] does, so several workers can each claim a
// different model.
func (b *Builder[T]) SkipLocked() *Builder[T] {
	return b.with(b.query.SkipLocked())
}

// NoWait fails the query at once when another transaction has locked a row
// it reads, as [db.Query.NoWait] does.
func (b *Builder[T]) NoWait() *Builder[T] {
	return b.with(b.query.NoWait())
}

// When applies fn when condition is true, for a clause that depends on
// input.
func (b *Builder[T]) When(condition bool, fn func(*Builder[T]) *Builder[T]) *Builder[T] {
	if !condition {
		return b
	}

	return fn(b)
}

// Scope applies a function that adds clauses, such as one that keeps the
// popular posts:
//
//	func Popular(q *model.Builder[Post]) *model.Builder[Post] {
//		return q.Where("votes", ">", 100).WhereNotNull("published_at")
//	}
//
//	posts, err := model.Query[Post]().Scope(Popular).Get(ctx)
func (b *Builder[T]) Scope(scope func(*Builder[T]) *Builder[T]) *Builder[T] {
	return scope(b)
}

// ToSQL returns the select statement the query runs with ctx, and its
// values.
func (b *Builder[T]) ToSQL(ctx context.Context) (string, []any, error) {
	return b.query.ToSQL(b.context(ctx))
}

// Get returns every matching model, with the relationships that With
// loads. No match is an empty slice, which encodes to JSON as [].
func (b *Builder[T]) Get(ctx context.Context) ([]T, error) {
	ctx = b.context(ctx)
	models, err := b.get(ctx, b.query)
	if err != nil {
		return models, err
	}

	return models, b.loadAll(ctx, models)
}

// get reads q's rows as models, without loading relationships. The rows of
// an element type scan with their join rows.
func (b *Builder[T]) get(ctx context.Context, q *db.Query) ([]T, error) {
	models := []T{}
	if b.schema.join == nil {
		return models, q.Get(ctx, &models)
	}

	rows := reflect.New(reflect.SliceOf(b.schema.rowType(reflect.TypeFor[T]()))).Elem()
	if err := q.Get(ctx, rows.Addr().Interface()); err != nil {
		return models, err
	}
	for i := range rows.Len() {
		models = append(models, b.schema.fromRow(rows.Index(i)).Interface().(T))
	}

	return models, nil
}

// First returns the first matching model. No match is a [*db.NotFoundError],
// which responds with a 404.
func (b *Builder[T]) First(ctx context.Context) (T, error) {
	return b.one(ctx, 1)
}

// Find returns the model whose ID is key. A string key is parsed to the ID
// field's type, so a route parameter works as it is, and one that doesn't
// parse, such as hello for an int64 ID, finds nothing. A key of another
// type, such as an int64 you already have, is used as it is.
func (b *Builder[T]) Find(ctx context.Context, key any) (T, error) {
	id := key
	if text, ok := key.(string); ok {
		parsed, ok := b.schema.parseKey(text)
		if !ok {
			var zero T
			return zero, &db.NotFoundError{Table: b.schema.table}
		}
		id = parsed
	}

	return b.Where(b.schema.key.Column, "=", id).First(ctx)
}

// Sole returns the only matching model. No match is a [*db.NotFoundError],
// and more than one is a [*db.MultipleRowsError].
func (b *Builder[T]) Sole(ctx context.Context) (T, error) {
	return b.one(ctx, 2)
}

// one reads up to limit models, and returns the one that matched, with its
// relationships loaded. No match is a [*db.NotFoundError], and more than
// one is a [*db.MultipleRowsError].
func (b *Builder[T]) one(ctx context.Context, limit int) (T, error) {
	ctx = b.context(ctx)
	var m T
	models, err := b.get(ctx, b.query.Limit(limit))
	switch {
	case err != nil:
		return m, err
	case len(models) == 0:
		return m, &db.NotFoundError{Table: b.schema.table}
	case len(models) > 1:
		return m, &db.MultipleRowsError{Table: b.schema.table}
	}
	m = models[0]

	return m, b.load(ctx, []reflect.Value{reflect.ValueOf(&m).Elem()})
}

// Count returns how many models match.
func (b *Builder[T]) Count(ctx context.Context) (int, error) {
	return b.query.Count(b.context(ctx))
}

// Exists reports whether any model matches.
func (b *Builder[T]) Exists(ctx context.Context) (bool, error) {
	return b.query.Exists(b.context(ctx))
}

// Pluck returns one column of every matching model, as V:
//
//	titles, err := model.Query[Post]().OrderBy("title").Pluck[string](ctx, "title")
func (b *Builder[T]) Pluck[V any](ctx context.Context, column string) ([]V, error) {
	values := []V{}
	err := b.query.Pluck(b.context(ctx), b.schema.column(column), &values)

	return values, err
}

// ChunkByID reads the matching models in pages of size, ordered by ID, as
// [db.Query.ChunkByID] does, so the loop may change or delete them.
// Each page loads the relationships that With names.
func (b *Builder[T]) ChunkByID(ctx context.Context, size int) iter.Seq2[[]T, error] {
	ctx = b.context(ctx)
	return func(yield func([]T, error) bool) {
		for models, err := range b.query.ChunkByIDFunc(ctx, size, b.schema.key.Column, b.get) {
			if err == nil {
				err = b.loadAll(ctx, models)
			}
			if !yield(models, err) || err != nil {
				return
			}
		}
	}
}

// LazyByID reads the models a page at a time, as ChunkByID does, and
// yields them one at a time.
func (b *Builder[T]) LazyByID(ctx context.Context, size int) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for models, err := range b.ChunkByID(ctx, size) {
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			for _, m := range models {
				if !yield(m, nil) {
					return
				}
			}
		}
	}
}

// Update sets the columns of every matching row, without reading them as
// models, and returns how many rows it changed. It sets updated_at too,
// when T has an UpdatedAt field and values doesn't.
func (b *Builder[T]) Update(ctx context.Context, values db.Values) (int64, error) {
	values, err := b.schema.encrypting(b.schema.touched(ctx, values))
	if err != nil {
		return 0, err
	}

	return b.query.Update(b.context(ctx), values)
}

// Delete deletes every matching row, without reading them as models, and
// returns how many it deleted.
func (b *Builder[T]) Delete(ctx context.Context) (int64, error) {
	return b.query.Delete(b.context(ctx))
}

// touched checks the columns of values and returns them with updated_at
// set, when the model has it and values doesn't.
func (s *schema) touched(ctx context.Context, values db.Values) db.Values {
	for column := range values {
		s.check(column)
	}
	if s.updatedAt == nil {
		return values
	}
	if _, ok := values[s.updatedAt.Column]; ok {
		return values
	}

	touched := maps.Clone(values)
	if touched == nil {
		touched = db.Values{}
	}
	touched[s.updatedAt.Column] = stampTime(ctx)

	return touched
}
