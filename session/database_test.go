package session_test

import (
	"os"
	"testing"
	"time"

	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/db/mysql"
	"github.com/laravel/go-framework/db/postgres"
	"github.com/laravel/go-framework/db/sqlite"
	"github.com/laravel/go-framework/session"
)

func TestTheDatabaseStoreCollectsOnlyExpiredSessions(t *testing.T) {
	for _, u := range []struct{ name, url string }{
		{"sqlite", "sqlite::memory:"},
		{"postgres", os.Getenv("OMEGA_TEST_POSTGRES_URL")},
		{"mysql", os.Getenv("OMEGA_TEST_MYSQL_URL")},
	} {
		t.Run(u.name, func(t *testing.T) {
			if u.url == "" {
				t.Skip("no database URL is set")
			}
			conn, err := db.Open(db.Config{URL: u.url}, sqlite.Driver, postgres.Driver, mysql.Driver)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = conn.Close() })

			ctx := t.Context()
			for _, statement := range []string{
				"drop table if exists sessiontest_sessions",
				"create table sessiontest_sessions (id varchar(255) primary key, user_id bigint null, ip_address varchar(45) null, user_agent text null, payload text not null, last_activity integer not null)",
			} {
				if _, err := conn.Exec(ctx, statement); err != nil {
					t.Fatal(err)
				}
			}

			store := session.NewDatabaseStore(conn, "sessiontest_sessions", time.Hour)
			fresh, stale, gone := session.NewID(), session.NewID(), session.NewID()
			for _, id := range []string{fresh, stale, gone} {
				if err := store.Write(ctx, id, []byte(`{"id":"`+id+`"}`)); err != nil {
					t.Fatal(err)
				}
			}
			// A second write replaces the first.
			if err := store.Write(ctx, fresh, []byte(`{"cart":3}`)); err != nil {
				t.Fatal(err)
			}
			if err := store.Destroy(ctx, gone); err != nil {
				t.Fatal(err)
			}
			idle := time.Now().Add(-time.Hour - time.Minute).Unix()
			if _, err := conn.Exec(ctx, "update sessiontest_sessions set last_activity = ? where id = ?", idle, stale); err != nil {
				t.Fatal(err)
			}

			if payload, err := store.Read(ctx, stale); payload != nil || err != nil {
				t.Errorf("an expired session read as %q (%v), want nothing", payload, err)
			}
			if err := store.CollectGarbage(ctx); err != nil {
				t.Fatal(err)
			}

			var ids []string
			if err := conn.Select(ctx, &ids, "select id from sessiontest_sessions"); err != nil {
				t.Fatal(err)
			}
			if len(ids) != 1 || ids[0] != fresh {
				t.Errorf("the table holds %v, want only the fresh session", ids)
			}
			if payload, err := store.Read(ctx, fresh); string(payload) != `{"cart":3}` || err != nil {
				t.Errorf("the fresh session read as %q (%v)", payload, err)
			}
		})
	}
}
