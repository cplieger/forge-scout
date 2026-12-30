package keep

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/cplieger/go/sqlitestore"
)

// Everyone stands in the place of a person for what all of them see together, which is
// what is counted.
const Everyone int64 = -1

// What a person sees and acts with. @person is them, and their number is never 0. Where
// it stands before another value of its query, that one has a name too: ?1 would be the
// same value.
const (
	// theirs holds where the connection c is an account of theirs, or everybody's.
	theirs = `(c.shared = 1 or c.person = @person or @person = ` + everyone + `)`
	// shown holds where k, which keeps an item for c, shows it to them: everybody sees
	// what belongs to an owner that a connection names.
	shown = `(k.listed = 1 or ` + theirs + `)`
	// forThem holds where the row w is theirs or everybody's.
	forThem = `(w.person is null or w.person = @person or @person = ` + everyone + `)`
	// concerns holds where the reason w of the item i waits for them: what they opened
	// themselves is not from somebody else.
	concerns = `(` + forThem + ` and not (w.reason = 'from_someone_else' and exists(select 1 from connections c
		where c.site = w.site and (c.person = @person or @person = ` + everyone + `) and lower(c.account) = lower(i.author))))`

	everyone = `-1`
)

// Settle takes the connections away from everybody who is not here any more, with their
// mutes and their marks, and reports whether it took any connection. Such a connection
// belongs to nobody then: it goes on reading for all, and acts for none.
func (s *Store) Settle(ctx context.Context, here []int64) (took bool, _ error) {
	if here == nil {
		here = []int64{} // null would be one of them
	}
	ids, err := json.Marshal(here)
	if err != nil {
		return false, err
	}
	const gone = ` where person is not null and person not in (select value from json_each(?))`
	var n int
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return tx.QueryRowContext(ctx, `select (select count(*) from connections`+gone+`) + (select count(*) from mutes`+gone+`) + (select count(*) from marks`+gone+`)`,
			ids, ids, ids).Scan(&n)
	})
	if err != nil || n == 0 {
		return false, err
	}
	err = s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		res, failed := tx.ExecContext(ctx, `update connections set person = null, revision = `+anew+gone, ids)
		if failed != nil {
			return failed
		}
		n, failed := res.RowsAffected()
		took = n > 0
		return errors.Join(failed,
			exec(ctx, tx, `delete from waiting`+gone, ids), exec(ctx, tx, `delete from mutes`+gone, ids), exec(ctx, tx, `delete from marks`+gone, ids),
			changed(ctx, tx, ChangedConnections, ChangedWaiting, ChangedMutes),
		)
	})
	return took && err == nil, err
}
