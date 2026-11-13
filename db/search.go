package db

import (
	"errors"
	"fmt"
	"strings"
)

// A FullText is a full-text search: rows whose columns hold the terms as
// words, rather than as an exact substring. Pass it to
// [Query.WhereFullText] to keep the matching rows, and to
// [Query.OrderByRelevance] to put the best matches first:
//
//	search := db.FullText{Columns: []string{"title", "body"}, Terms: "query builder"}
//
//	err := db.Table("articles").WhereFullText(search).OrderByRelevance(search).Limit(10).Get(ctx, &articles)
//
// Searches run on PostgreSQL, MySQL, and MariaDB, on columns with a full-text
// index on exactly the searched columns, which [Blueprint.FullText] creates.
type FullText struct {
	// Columns are the columns to search.
	Columns []string
	// Terms are the words to search for.
	Terms string
	// Mode is how the database reads the terms. The zero value reads them as
	// words, on every database.
	Mode SearchMode
	// Language is PostgreSQL's text search configuration, english when
	// empty. Search with the language of the columns' index, so the search
	// uses it. Other databases ignore it.
	Language string
}

// A SearchMode is how a [FullText] search reads its terms.
type SearchMode int

const (
	// NaturalLanguage reads the terms as words to find.
	NaturalLanguage SearchMode = iota
	// Phrase finds the words next to each other, in order, on PostgreSQL.
	Phrase
	// WebSearch reads the terms as a search engine does, on PostgreSQL:
	// quotes around a phrase, or between alternatives, and - before a word
	// to leave out.
	WebSearch
	// Boolean reads + before a required word, - before a word to leave
	// out, and * after a prefix, on MySQL and MariaDB. Ordinary input such
	// as taylor@example.com is a syntax error in this mode, so use it only
	// for terms that your application writes.
	Boolean
	// Expanded searches for the terms and for words from the best matches,
	// on MySQL and MariaDB.
	Expanded
)

// WhereFullText adds a condition that the search's columns match its terms.
func (q *Query) WhereFullText(search FullText) *Query {
	return q.add("and", func(conn *DB) (Expr, error) {
		d := conn.dialect
		sql, err := d.search(search, false)
		return Expr{SQL: sql, Args: []any{search.Terms}}, err
	})
}

// OrderByRelevance sorts the rows by how well they match the search, best
// first.
func (q *Query) OrderByRelevance(search FullText) *Query {
	return q.order(order{sql: func(conn *DB) (Expr, error) {
		d := conn.dialect
		sql, err := d.search(search, true)
		return Expr{SQL: sql + " desc", Args: []any{search.Terms}}, err
	}})
}

// search returns the search as a condition, or as its relevance score. On
// MySQL, match is both: a score, which is true when it isn't zero.
func (d Dialect) search(search FullText, relevance bool) (string, error) {
	if len(search.Columns) == 0 {
		return "", errors.New("db: a full-text search needs at least one column")
	}

	switch d {
	case Postgres:
		function := map[SearchMode]string{NaturalLanguage: "plainto_tsquery", Phrase: "phraseto_tsquery", WebSearch: "websearch_to_tsquery"}[search.Mode]
		if function == "" {
			return "", modeError(search.Mode, d)
		}
		language, err := searchLanguage(search.Language)
		if err != nil {
			return "", err
		}
		vector := tsvector(d, language, search.Columns)
		query := function + "('" + language + "', ?)"
		if relevance {
			return "ts_rank(" + vector + ", " + query + ")", nil
		}

		return "(" + vector + ") @@ " + query, nil
	case MySQL, MariaDB:
		mode := map[SearchMode]string{NaturalLanguage: " in natural language mode", Boolean: " in boolean mode", Expanded: " in natural language mode with query expansion"}[search.Mode]
		if mode == "" {
			return "", modeError(search.Mode, d)
		}
		columns := make([]string, len(search.Columns))
		for i, column := range search.Columns {
			columns[i] = d.Quote(column)
		}

		return "match (" + strings.Join(columns, ", ") + ") against (?" + mode + ")", nil
	}

	return "", errors.New("db: full-text search runs on PostgreSQL, MySQL, and MariaDB, not SQLite")
}

// tsvector returns PostgreSQL's text search vector of the columns, which a
// full-text index indexes and a search matches.
func tsvector(d Dialect, language string, columns []string) string {
	vectors := make([]string, len(columns))
	for i, column := range columns {
		// A null column would make the whole vector null.
		vectors[i] = "to_tsvector('" + language + "', coalesce(" + d.Quote(column) + ", ''))"
	}

	return strings.Join(vectors, " || ")
}

func searchLanguage(language string) (string, error) {
	if language == "" {
		return "english", nil
	}
	if !validKey(language) || strings.Contains(language, "-") {
		return "", fmt.Errorf("db: %q isn't a text search configuration's name: use letters, digits, and _", language)
	}

	return language, nil
}

func modeError(mode SearchMode, d Dialect) error {
	name := [...]string{"NaturalLanguage", "Phrase", "WebSearch", "Boolean", "Expanded"}[mode]
	runs := "PostgreSQL"
	if mode == Boolean || mode == Expanded {
		runs = "MySQL and MariaDB"
	}

	return fmt.Errorf("db: the %s search mode runs on %s, not %s", name, runs, d)
}
