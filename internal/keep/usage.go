package keep

import (
	"context"
	"database/sql"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/sqlitestore"
)

// Usage is what was taken of each site's limits when it was last saved.
func (s *Store) Usage(ctx context.Context) (all []forge.Usage, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (u forge.Usage, err error) {
			err = r.Scan(&u.Pool.Site, &u.Pool.Kind, &u.Pool.Account, &u.Pool.Name, &u.Minute, &u.Calls)
			return u, err
		}, `select site, kind, account, pool, minute, calls from usage order by site, kind, account, pool, minute limit 100000`)
		return err
	})
	return all, err
}

// SaveUsage puts all in the place of what was saved.
func (s *Store) SaveUsage(ctx context.Context, all []forge.Usage) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		if _, err := tx.ExecContext(ctx, `delete from usage`); err != nil {
			return err
		}
		for i := range all {
			u := &all[i]
			if _, err := tx.ExecContext(ctx, `insert into usage(site, kind, account, pool, minute, calls) values(?, ?, ?, ?, ?, ?)`,
				u.Pool.Site, u.Pool.Kind, u.Pool.Account, u.Pool.Name, u.Minute, u.Calls); err != nil {
				return err
			}
		}
		return nil
	})
}
