package db

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"net/url"
	"regexp"
	"strings"
	"sync"
)

// openReaders opens a pool for each of cfg.ReadHosts: cfg.URL with its host
// replaced, so a replica keeps the writer's credentials, database, and
// options.
func openReaders(cfg Config, driver Driver) ([]*sql.DB, error) {
	if len(cfg.ReadHosts) == 0 {
		return nil, nil
	}
	u, err := url.Parse(cfg.URL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("db: read hosts need a database server's URL, such as postgres://user@primary/app, but the URL is %s", redact(cfg.URL))
	}

	var readers []*sql.DB
	for _, host := range cfg.ReadHosts {
		u.Host = host
		replica := cfg
		replica.URL = u.String()
		pool, _, err := driver.Open(replica)
		if err != nil {
			for _, reader := range readers {
				_ = reader.Close()
			}
			return nil, fmt.Errorf("db: the read host %s: %w", host, err)
		}
		readers = append(readers, pool)
	}

	return readers, nil
}

// Writer returns a copy of d whose reads use the writer, not a read
// replica, such as for a row that another request has just written:
//
//	err := db.Table("orders").On(db.From(r).Writer()).Find(r, &order, id)
//
// On a connection without read hosts, Writer returns d.
func (d *DB) Writer() *DB {
	if len(d.readers) == 0 {
		return d
	}
	writer := *d
	writer.readers = nil

	return &writer
}

// TrackWrites returns a context in which a sticky connection remembers that
// it wrote, so its later reads in the context use the writer. Writes made
// before it don't count. Each request, console command, and queued job
// starts with one, so code of your own needs it only for a unit of work
// that runs outside them, such as each message a long-running consumer
// handles.
func TrackWrites(ctx context.Context) context.Context {
	return context.WithValue(ctx, writesKey{}, &writes{pools: map[*sql.DB]bool{}})
}

// ReadFromWriter makes every later read in the context's request or
// command use the writer, on every connection, as though each had written:
//
//	db.ReadFromWriter(r.Context())
//
// Outside a request or command, use the context it returns.
func ReadFromWriter(ctx context.Context) context.Context {
	w := writesIn(ctx)
	if w == nil {
		ctx = TrackWrites(ctx)
		w = writesIn(ctx)
	}
	w.mu.Lock()
	w.all = true
	w.mu.Unlock()

	return ctx
}

type writesKey struct{}

// writes records the connections that a request or command wrote to, by
// their writer's pool.
type writes struct {
	mu    sync.Mutex
	pools map[*sql.DB]bool
	all   bool
}

func writesIn(ctx context.Context) *writes {
	w, _ := ctx.Value(writesKey{}).(*writes)

	return w
}

// reader returns the pool that runs query: a read replica for a select
// outside a transaction, unless the context reads from the writer, and the
// writer otherwise. A statement that the writer runs counts as a write for
// a sticky connection.
func (d *DB) reader(ctx context.Context, query string) *sql.DB {
	if len(d.readers) == 0 {
		return d.pool
	}
	if !isSelect(query) {
		d.wrote(ctx)
		return d.pool
	}
	if w := writesIn(ctx); w != nil {
		w.mu.Lock()
		writer := w.all || d.sticky && w.pools[d.pool]
		w.mu.Unlock()
		if writer {
			return d.pool
		}
	}

	return d.readers[rand.IntN(len(d.readers))]
}

// wrote records a write to a sticky connection in the context.
func (d *DB) wrote(ctx context.Context) {
	if !d.sticky {
		return
	}
	if w := writesIn(ctx); w != nil {
		w.mu.Lock()
		w.pools[d.pool] = true
		w.mu.Unlock()
	}
}

// isSelect reports whether a statement only reads, so a replica may run
// it. A statement that may write, such as insert ... returning, or a with
// clause, which may hold one on PostgreSQL, runs on the writer. So does a
// locking read, since a replica can't lock the writer's rows.
func isSelect(query string) bool {
	query = strings.TrimLeft(query, " \t\r\n(")
	if len(query) < 6 || !strings.EqualFold(query[:6], "select") {
		return false
	}

	return !locking.MatchString(query)
}

// locking matches the lock clauses of PostgreSQL, MySQL, and MariaDB. A
// match inside a string literal sends a read to the writer, which is safe.
var locking = regexp.MustCompile(`(?i)\bfor\s+(update|share|no\s+key\s+update|key\s+share)\b|\block\s+in\s+share\s+mode\b`)
