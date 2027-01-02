package keep

import (
	"context"
	"database/sql"
	"math"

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

// SaveUsage keeps all, which is everything of the last hour, and forgets what is older.
func (s *Store) SaveUsage(ctx context.Context, all []forge.Usage) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		oldest := int64(math.MaxInt64)
		for i := range all {
			u := &all[i]
			oldest = min(oldest, u.Minute)
			if err := exec(ctx, tx, `insert into usage(site, kind, account, pool, minute, calls) values(?, ?, ?, ?, ?, ?)
				on conflict do update set calls = excluded.calls where calls <> excluded.calls`,
				u.Pool.Site, u.Pool.Kind, u.Pool.Account, u.Pool.Name, u.Minute, u.Calls); err != nil {
				return err
			}
		}
		return exec(ctx, tx, `delete from usage where minute < ?`, oldest)
	})
}
