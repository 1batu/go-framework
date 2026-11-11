package model

import (
	"context"
	"fmt"
	"reflect"

	"github.com/laravel/go-framework/db"
)

// Attach links the model to the related models whose keys are given, on a
// belongs_to_many relationship, by inserting a join row for each:
//
//	err := model.Attach(ctx, conn, &post, "tags", rust.ID, release.ID)
//
// A key that's already linked gets a second join row, or fails on the join
// table's unique index. To link only the keys that aren't linked yet, use
// [Sync].
func Attach[T, K any](ctx context.Context, conn *db.DB, m *T, relation string, keys ...K) error {
	join, err := joinOf(m, relation, "Attach")
	if err != nil || len(keys) == 0 {
		return err
	}

	rows := make([]db.Values, len(keys))
	for i, key := range keys {
		rows[i] = db.Values{join.parentColumn: join.key, join.relatedColumn: key}
	}

	return conn.Table(join.table).Insert(ctx, rows...)
}

// Detach unlinks the model from the related models whose keys are given, by
// deleting their join rows, and returns how many it deleted. To unlink
// every related model, [Sync] an empty list.
func Detach[T, K any](ctx context.Context, conn *db.DB, m *T, relation string, keys ...K) (int64, error) {
	join, err := joinOf(m, relation, "Detach")
	if err != nil || len(keys) == 0 {
		return 0, err
	}

	return conn.Table(join.table).Where(join.parentColumn, "=", join.key).WhereIn(join.relatedColumn, keys).Delete(ctx)
}

// Changes are the keys that [Sync] or [Toggle] linked and unlinked.
type Changes[K any] struct {
	Attached []K `json:"attached"`
	Detached []K `json:"detached"`
}

// Sync links the model to exactly the related models whose keys are given,
// such as the tags a form picked. It attaches the keys that aren't linked
// and detaches the linked keys that aren't given, in a transaction:
//
//	changes, err := model.Sync(ctx, conn, &post, "tags", form.TagIDs)
//
// An empty list unlinks every related model.
func Sync[T, K any](ctx context.Context, conn *db.DB, m *T, relation string, keys []K) (Changes[K], error) {
	return relink(ctx, conn, m, relation, "Sync", func(linked []K) Changes[K] {
		changes := Changes[K]{Attached: []K{}, Detached: []K{}}
		wanted := map[string]bool{}
		for _, key := range keys {
			wanted[keyString(key)] = true
		}
		kept := map[string]bool{}
		for _, key := range linked {
			if wanted[keyString(key)] {
				kept[keyString(key)] = true
			} else {
				changes.Detached = append(changes.Detached, key)
			}
		}
		for _, key := range keys {
			if !kept[keyString(key)] {
				kept[keyString(key)] = true
				changes.Attached = append(changes.Attached, key)
			}
		}

		return changes
	})
}

// Toggle flips whether the model links to each related model whose key is
// given, such as the tags a user clicks on and off. It detaches the keys
// that are linked and attaches the others, in a transaction:
//
//	changes, err := model.Toggle(ctx, conn, &post, "tags", []int64{tag.ID})
func Toggle[T, K any](ctx context.Context, conn *db.DB, m *T, relation string, keys []K) (Changes[K], error) {
	return relink(ctx, conn, m, relation, "Toggle", func(linked []K) Changes[K] {
		changes := Changes[K]{Attached: []K{}, Detached: []K{}}
		isLinked := map[string]bool{}
		for _, key := range linked {
			isLinked[keyString(key)] = true
		}
		handled := map[string]bool{}
		for _, key := range keys {
			if handled[keyString(key)] {
				continue
			}
			handled[keyString(key)] = true
			if isLinked[keyString(key)] {
				changes.Detached = append(changes.Detached, key)
			} else {
				changes.Attached = append(changes.Attached, key)
			}
		}

		return changes
	})
}

// relink reads the keys the model links to, and attaches and detaches the
// keys that change returns for them, in a transaction.
func relink[T, K any](ctx context.Context, conn *db.DB, m *T, relation, operation string, change func(linked []K) Changes[K]) (Changes[K], error) {
	none := Changes[K]{Attached: []K{}, Detached: []K{}}
	join, err := joinOf(m, relation, operation)
	if err != nil {
		return none, err
	}

	var changes Changes[K]
	err = conn.Transaction(ctx, func(tx *db.DB) error {
		var linked []K
		err := tx.Table(join.table).Where(join.parentColumn, "=", join.key).OrderBy(join.relatedColumn).Pluck(ctx, join.relatedColumn, &linked)
		if err != nil {
			return err
		}
		changes = change(linked)

		if _, err := Detach(ctx, tx, m, relation, changes.Detached...); err != nil {
			return err
		}

		return Attach(ctx, tx, m, relation, changes.Attached...)
	})
	if err != nil {
		return none, err
	}

	return changes, nil
}

// A join is the join table of one model's belongs_to_many relationship.
type join struct {
	table, parentColumn, relatedColumn string
	// key is the model's key, which its join rows hold.
	key any
}

// joinOf returns the join table of m's relationship. It panics when the
// relationship isn't belongs_to_many, and returns an error when m has no ID
// yet.
func joinOf[T any](m *T, relation, operation string) (join, error) {
	s := schemaOf[T]()
	r := s.relation(relation)
	if r.kind != belongsToMany {
		panic(fmt.Sprintf("model: %s writes a join table, but %s's %s is a %s relationship, not belongs_to_many", operation, s.name, relation, r.kind))
	}
	v := reflect.ValueOf(m).Elem()
	if err := s.requireID(v, operation); err != nil {
		return join{}, err
	}

	related := schemaFor(r.related)

	return join{r.joinTable(s, related), r.parentColumnFor(s), r.relatedColumnFor(related), s.keyOf(v)}, nil
}
