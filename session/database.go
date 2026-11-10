package session

import (
	"context"
	"time"

	"github.com/laravel/go-framework/db"
)

// DatabaseStore keeps sessions in a database table with Laravel's columns:
// id, user_id, ip_address, user_agent, payload, and last_activity, a Unix
// time in seconds. The store writes id, payload, and last_activity, and
// leaves the others null.
type DatabaseStore struct {
	conn     *db.DB
	table    string
	lifetime time.Duration
}

// NewDatabaseStore returns a store that keeps sessions in table, such as
// sessions. Sessions expire once they are idle for lifetime.
func NewDatabaseStore(conn *db.DB, table string, lifetime time.Duration) *DatabaseStore {
	return &DatabaseStore{conn: conn, table: table, lifetime: lifetime}
}

func (d *DatabaseStore) Read(ctx context.Context, id string) ([]byte, error) {
	var rows []struct {
		Payload      string
		LastActivity int64
	}
	err := d.conn.Table(d.table).Select("payload", "last_activity").Where("id", "=", id).Get(ctx, &rows)
	if err != nil || len(rows) == 0 || rows[0].LastActivity < d.idleSince() {
		return nil, err
	}

	return []byte(rows[0].Payload), nil
}

func (d *DatabaseStore) Write(ctx context.Context, id string, payload []byte) error {
	row := db.Values{"id": id, "payload": string(payload), "last_activity": time.Now().Unix()}
	_, err := d.conn.Table(d.table).Upsert(ctx, []db.Values{row}, []string{"id"}, nil)

	return err
}

func (d *DatabaseStore) Destroy(ctx context.Context, id string) error {
	_, err := d.conn.Table(d.table).Where("id", "=", id).Delete(ctx)

	return err
}

// CollectGarbage deletes the sessions that have been idle for longer than
// the lifetime.
func (d *DatabaseStore) CollectGarbage(ctx context.Context) error {
	_, err := d.conn.Table(d.table).Where("last_activity", "<", d.idleSince()).Delete(ctx)

	return err
}

// idleSince returns the Unix time before which a session's last activity
// means it has expired.
func (d *DatabaseStore) idleSince() int64 {
	return time.Now().Add(-d.lifetime).Unix()
}
