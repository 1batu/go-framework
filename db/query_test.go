package db_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/laravel/go-framework/db"
)

func titles(t *testing.T, q *db.Query) []string {
	t.Helper()

	var got []string
	if err := q.Pluck(t.Context(), "title", &got); err != nil {
		t.Fatal(err)
	}

	return got
}

func TestUnionsCombineRowsUnderTheFirstQuerysOrderAndLimit(t *testing.T) {
	each(t, func(t *testing.T, conn *db.DB) {
		ctx := conn.Context(t.Context())
		posts := db.Table("dbtest_posts").On(conn).Select("title", "votes")
		few := posts.Where("votes", "<", 20)
		many := posts.Where("votes", ">", 400)

		var got []struct {
			Title string
			Votes int64
		}
		if err := few.Union(many).OrderByDesc("votes").Get(ctx, &got); err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0].Title != "Draft" || got[1].Title != "Hello" {
			t.Errorf("Union read %+v, want Draft then Hello", got)
		}

		if err := few.Union(many).OrderBy("votes").Limit(1).Get(ctx, &got); err != nil || len(got) != 1 || got[0].Title != "Hello" {
			t.Errorf("Limit on a union read %+v (%v), want Hello alone", got, err)
		}

		all := db.Table("dbtest_posts").On(conn).Select("title")
		if count, err := all.Union(all).Count(ctx); err != nil || count != 3 {
			t.Errorf("Union with itself counts %d (%v), want 3 distinct rows", count, err)
		}
		if count, err := all.UnionAll(all).Count(ctx); err != nil || count != 6 {
			t.Errorf("UnionAll with itself counts %d (%v), want 6", count, err)
		}
		if exists, err := few.Union(many).Exists(ctx); err != nil || !exists {
			t.Errorf("Exists on a union = %t (%v), want true", exists, err)
		}

		if _, _, err := few.Union(many).LockForUpdate().ToSQL(ctx); err == nil {
			t.Error("a locked union compiled, want an error")
		}
	})
}

func TestDateClausesCompareParts(t *testing.T) {
	each(t, func(t *testing.T, conn *db.DB) {
		posts := db.Table("dbtest_posts").On(conn).OrderBy("id")
		cases := []struct {
			name  string
			query *db.Query
			want  []string
		}{
			{"date as text", posts.WhereDate("published_at", "=", "2026-11-10"), []string{"Hello", "Popular"}},
			{"date from a time", posts.WhereDate("published_at", "=", time.Date(2026, 11, 10, 23, 59, 0, 0, time.UTC)), []string{"Hello", "Popular"}},
			{"date before", posts.WhereDate("published_at", "<", "2026-11-10"), nil},
			{"time", posts.WhereTime("published_at", ">=", "12:00:00"), []string{"Hello", "Popular"}},
			{"time after", posts.WhereTime("published_at", ">", "12:00:00"), nil},
			{"year", posts.WhereYear("published_at", "=", 2026), []string{"Hello", "Popular"}},
			{"month", posts.WhereMonth("published_at", "=", 11), []string{"Hello", "Popular"}},
			{"another month", posts.WhereMonth("published_at", "=", 10), nil},
			{"day", posts.WhereDay("published_at", ">", 9), []string{"Hello", "Popular"}},
		}
		for _, c := range cases {
			if diff := cmp.Diff(c.want, titles(t, c.query)); diff != "" {
				t.Errorf("%s: titles differ (-want +got):\n%s", c.name, diff)
			}
		}
	})
}

func TestCountDistinctAndInsertUsing(t *testing.T) {
	each(t, func(t *testing.T, conn *db.DB) {
		ctx := conn.Context(t.Context())
		other := insert(t, conn, "dbtest_users", db.Values{"name": "Abigail", "email": "abigail@laravel.com"})
		insert(t, conn, "dbtest_posts", db.Values{"user_id": other, "title": "Second", "votes": 12})

		posts := db.Table("dbtest_posts").On(conn)
		if count, err := posts.CountDistinct(ctx, "user_id"); err != nil || count != 2 {
			t.Errorf("CountDistinct(user_id) = %d (%v), want 2", count, err)
		}
		if count, err := posts.CountDistinct(ctx, "votes"); err != nil || count != 3 {
			t.Errorf("CountDistinct(votes) = %d (%v), want 3", count, err)
		}
		if count, err := posts.Distinct().Select("votes").CountDistinct(ctx, "votes"); err != nil || count != 3 {
			t.Errorf("CountDistinct on a distinct query = %d (%v), want 3", count, err)
		}

		popular := posts.Select("user_id", "title", "votes").Where("votes", ">", 90)
		n, err := posts.InsertUsing(ctx, []string{"user_id", "title", "votes"}, popular)
		if err != nil || n != 2 {
			t.Fatalf("InsertUsing inserted %d (%v), want 2", n, err)
		}
		if diff := cmp.Diff([]string{"Draft", "Draft", "Popular", "Popular"}, titles(t, posts.Where("votes", ">", 90).OrderBy("title"))); diff != "" {
			t.Errorf("titles differ (-want +got):\n%s", diff)
		}
	})
}

type Setting struct {
	ID      int64
	Name    string
	Options string
}

func TestJSONPathsReadCompareAndWriteDocuments(t *testing.T) {
	eachDatabase(t, func(t *testing.T, conn *db.DB) {
		ctx := conn.Context(t.Context())
		create(t, conn, "dbtest_settings", func(table *db.Blueprint) {
			table.ID()
			table.String("name")
			table.JSON("options")
		})
		settings := db.Table("dbtest_settings").On(conn)
		err := settings.Insert(ctx,
			db.Values{"name": "taylor", "options": `{"language": "en", "languages": ["en", "de"], "size": 3, "notifications": {"mentions": true}, "theme": "dark"}`},
			db.Values{"name": "abigail", "options": `{"language": "fr", "languages": ["fr"], "size": 12, "notifications": {"mentions": false}}`},
		)
		if err != nil {
			t.Fatal(err)
		}

		names := func(q *db.Query) []string {
			t.Helper()
			var got []string
			if err := q.OrderBy("id").Pluck(ctx, "name", &got); err != nil {
				t.Fatal(err)
			}
			return got
		}
		cases := []struct {
			name  string
			query *db.Query
			want  []string
		}{
			{"a key", settings.Where("options->language", "=", "en"), []string{"taylor"}},
			{"an element", settings.Where("options->languages[0]", "=", "fr"), []string{"abigail"}},
			{"a nested boolean", settings.Where("options->notifications->mentions", "=", true), []string{"taylor"}},
			{"a number", settings.Where("options->size", ">", 5), []string{"abigail"}},
			{"a number equal", settings.Where("options->size", "=", 3), []string{"taylor"}},
			{"a missing key", settings.WhereNull("options->theme"), []string{"abigail"}},
			{"a list", settings.WhereIn("options->language", []string{"fr", "de"}), []string{"abigail"}},
			{"a range", settings.WhereBetween("options->size", 10, 20), []string{"abigail"}},
			{"contains", settings.WhereJSONContains("options->languages", "de"), []string{"taylor"}},
			{"contains each", settings.WhereJSONContains("options->languages", []string{"de", "en"}), []string{"taylor"}},
			{"contains some", settings.WhereJSONContains("options->languages", []string{"de", "fr"}), nil},
			{"doesn't contain", settings.WhereJSONDoesntContain("options->languages", "de"), []string{"abigail"}},
			{"a missing path doesn't contain", settings.WhereJSONDoesntContain("options->missing", "de"), []string{"taylor", "abigail"}},
			{"length", settings.WhereJSONLength("options->languages", ">", 1), []string{"taylor"}},
			{"ordered by a key", settings.OrderByDesc("options->language"), []string{"abigail", "taylor"}},
		}
		for _, c := range cases {
			if diff := cmp.Diff(c.want, names(c.query)); diff != "" {
				t.Errorf("%s: names differ (-want +got):\n%s", c.name, diff)
			}
		}

		// MariaDB keeps JSON as text, so it sorts 12 before 3.
		if conn.Dialect() != db.MariaDB {
			if diff := cmp.Diff([]string{"abigail", "taylor"}, names(settings.OrderByDesc("options->size"))); diff != "" {
				t.Errorf("ordered by a number: names differ (-want +got):\n%s", diff)
			}
		}

		var languages []string
		if err := settings.OrderBy("id").Pluck(ctx, "options->language", &languages); err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff([]string{"en", "fr"}, languages); diff != "" {
			t.Errorf("languages differ (-want +got):\n%s", diff)
		}
		var selected []struct{ Language string }
		if err := settings.Select("options->language as language").OrderBy("id").Get(ctx, &selected); err != nil || len(selected) != 2 || selected[1].Language != "fr" {
			t.Errorf("selected %+v (%v), want an alias holding fr", selected, err)
		}

		n, err := settings.Where("name", "=", "taylor").Update(ctx, db.Values{"options->language": "es", "options->size": 4, "options->notifications->mentions": false, "name": "otwell"})
		if err != nil || n != 1 {
			t.Fatalf("Update matched %d (%v), want 1", n, err)
		}
		if diff := cmp.Diff([]string{"otwell"}, names(settings.Where("options->language", "=", "es").Where("options->size", "=", 4).Where("options->notifications->mentions", "=", false).WhereJSONContains("options->languages", "de"))); diff != "" {
			t.Errorf("after Update, names differ (-want +got):\n%s", diff)
		}

		if _, err := settings.Where("options->bad key", "=", 1).Count(ctx); err == nil || !strings.Contains(err.Error(), "bad key") {
			t.Errorf("a key with a space counted with %v, want an error that names it", err)
		}
	})
}

func TestFullTextSearchesFindAndRankWords(t *testing.T) {
	eachDatabase(t, func(t *testing.T, conn *db.DB) {
		ctx := conn.Context(t.Context())
		search := db.FullText{Columns: []string{"title", "body"}, Terms: "database"}
		if conn.Dialect() == db.SQLite {
			if _, err := db.Table("articles").On(conn).WhereFullText(search).Count(ctx); err == nil || !strings.Contains(err.Error(), "not SQLite") {
				t.Errorf("a search on SQLite ran with %v, want an error", err)
			}
			err := conn.Schema().Create(ctx, "dbtest_articles", func(table *db.Blueprint) { table.FullText("title") })
			if err == nil || !strings.Contains(err.Error(), "not SQLite") {
				t.Errorf("a full-text index on SQLite was created with %v, want an error", err)
			}
			return
		}

		create(t, conn, "dbtest_articles", func(table *db.Blueprint) {
			table.ID()
			table.String("title")
			table.Text("body").Nullable()
			table.FullText("title", "body")
		})
		articles := db.Table("dbtest_articles").On(conn)
		err := articles.Insert(ctx,
			db.Values{"title": "Gardening", "body": "Tomatoes need sun and water"},
			db.Values{"title": "Database tips", "body": "Index the database columns that your database queries filter"},
			db.Values{"title": "Cooking", "body": "A database of recipes"},
			db.Values{"title": "Nothing", "body": nil},
		)
		if err != nil {
			t.Fatal(err)
		}

		if diff := cmp.Diff([]string{"Database tips", "Cooking"}, titles(t, articles.WhereFullText(search).OrderByRelevance(search))); diff != "" {
			t.Errorf("titles differ (-want +got):\n%s", diff)
		}

		other := db.WebSearch
		if conn.Dialect() != db.Postgres {
			other = db.Boolean
		}
		mode := db.FullText{Columns: []string{"title", "body"}, Terms: "database -recipes", Mode: other}
		if diff := cmp.Diff([]string{"Database tips"}, titles(t, articles.WhereFullText(mode))); diff != "" {
			t.Errorf("%v titles differ (-want +got):\n%s", other, diff)
		}

		wrong := db.Boolean
		if conn.Dialect() != db.Postgres {
			wrong = db.WebSearch
		}
		if _, err := articles.WhereFullText(db.FullText{Columns: []string{"title"}, Terms: "x", Mode: wrong}).Count(ctx); err == nil || !strings.Contains(err.Error(), "search mode runs on") {
			t.Errorf("another database's mode ran with %v, want an error", err)
		}
	})
}
