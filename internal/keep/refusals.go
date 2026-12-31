package keep

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/cplieger/go/sqlitestore"
)

// forgiven ends the refusals of a connection.
const forgiven = `delete from refusals where connection = ?`

// Refusal is how often in a row a site has not taken the token of a connection. It ends
// with the next save of the connection.
type Refusal struct {
	// Since is when that began, and Last the time of the last try.
	Since, Last time.Time
	Reason      string
	Times       int
}

// Refusal is that of the connection, the zero one where the site takes its token.
func (s *Store) Refusal(ctx context.Context, connection int64) (r Refusal, _ error) {
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		var since, last int64
		err := tx.QueryRowContext(ctx, `select times, since_at, last_at, reason from refusals where connection = ?`, connection).Scan(&r.Times, &since, &last, &r.Reason)
		r.Since, r.Last = time.UnixMilli(since).UTC(), time.UnixMilli(last).UTC()
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Refusal{}, nil
	}
	return r, err
}

// SaveRefusal keeps r for the token that c has, and forgets it for the zero one. Where
// somebody has connected it again since, nothing is kept.
func (s *Store) SaveRefusal(ctx context.Context, c *Connection, r *Refusal) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		if r.Times == 0 {
			return exec(ctx, tx, forgiven, c.ID)
		}
		return exec(ctx, tx, `insert into refusals(connection, times, since_at, last_at, reason) select id, ?2, ?3, ?4, ?5 from connections where id = ?1 and binding = ?6
			on conflict(connection) do update set times = ?2, since_at = ?3, last_at = ?4, reason = ?5`,
			c.ID, r.Times, r.Since.UnixMilli(), r.Last.UnixMilli(), r.Reason, c.Binding)
	})
}
