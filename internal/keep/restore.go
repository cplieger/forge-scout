package keep

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/cplieger/go/sqlitestore"
)

// restored takes the token of each connection over from today, since no backup holds
// one: where it leads to the same address and the same account, and belongs to the same
// person, who names every owner today that they named then: what somebody gave for
// themselves, or has taken off since, is not everybody's by a backup. With it comes
// the number it is sealed for. Every other connection stays as the backup has it, and a
// person has to sign in there again.
func restored(ctx context.Context, today, tx *sqlitestore.Tx) error {
	// The first reading goes on where the backup ends, or its days since would count
	// as days without a run.
	return errors.Join(exec(ctx, tx, `update sites set runs_until = (select max(started_at) from counted_runs where site = sites.id)`), signInsOf(ctx, today, tx), noteLost(ctx, today, tx))
}

// noteLost notes which of today's connections go without their token from now on.
func noteLost(ctx context.Context, today, tx *sqlitestore.Tx) error {
	if err := exec(ctx, tx, `delete from restore_lost`); err != nil || today == nil {
		return err
	}
	all, err := texts(ctx, today, `select key from connections where token is not null`)
	for _, key := range all {
		err = errors.Join(err, exec(ctx, tx, `insert into restore_lost(key, here) select ?1, exists(select 1 from connections where key = ?1)
			where not exists(select 1 from connections where key = ?1 and token is not null)`, key))
	}
	return err
}

func texts(ctx context.Context, tx *sqlitestore.Tx, query string) ([]string, error) {
	return sqlitestore.All(ctx, tx, func(r *sql.Rows) (s string, err error) { err = r.Scan(&s); return s, err }, query)
}

func signInsOf(ctx context.Context, today, tx *sqlitestore.Tx) error {
	if today == nil {
		return nil
	}
	type signIn struct {
		key, kind, web, api, token string
		owners                     string
		account, binding           int64
		person                     sql.NullInt64
		home, shared               bool
	}
	all, err := sqlitestore.All(ctx, today, func(r *sql.Rows) (v signIn, err error) {
		err = r.Scan(&v.key, &v.kind, &v.web, &v.api, &v.home, &v.account, &v.binding, &v.token, &v.person, &v.shared, &v.owners)
		return v, err
	}, `select c.key, s.kind, s.web, c.api, c.home, c.account_id, c.binding, c.token, c.person, c.shared,
		(select json_group_array(lower(owner)) from connection_owners where connection = c.id) from connections c join sites s on s.id = c.site where c.token is not null`)
	if err != nil {
		return err
	}
	for i := range all {
		v := &all[i]
		if err := exec(ctx, tx, `update connections set token = ?, binding = ? where key = ? and api = ? and home = ? and account_id = ? and person is ? and shared = ?
			and not exists(select 1 from connection_owners o where o.connection = connections.id and lower(o.owner) not in (select value from json_each(?)))
			and exists(select 1 from sites s where s.id = connections.site and s.kind = ? and s.web = ?)`, v.token, v.binding, v.key, v.api, v.home, v.account, v.person, v.shared, v.owners, v.kind, v.web); err != nil {
			return err
		}
	}
	return nil
}

// wentBack does the same after a way back to an earlier state, whose own tokens are
// from then: one that was renewed or taken away since does not come back. One that the
// restore alone took away does, as long as nobody has connected or removed it since.
func wentBack(ctx context.Context, today, tx *sqlitestore.Tx) error {
	// What a site refused then was another token.
	if err := exec(ctx, tx, `delete from refusals`); err != nil || today == nil {
		return err
	}
	lost, err := texts(ctx, today, `select l.key from restore_lost l left join connections c on c.key = l.key where c.token is null and l.here = (c.key is not null)`)
	if err != nil {
		return err
	}
	keys, err := json.Marshal(append([]string{}, lost...))
	if err != nil {
		return err
	}
	return errors.Join(exec(ctx, tx, `update connections set token = null where key not in (select value from json_each(?))`, string(keys)),
		exec(ctx, tx, `delete from restore_lost`), signInsOf(ctx, today, tx))
}
