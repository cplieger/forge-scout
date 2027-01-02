package keep

import (
	"context"
	"database/sql"
	"testing"

	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// TestTheWayBackGivesATokenAgain brings a backup back in which one connection is missing and
// two lead to another address, and then goes back. Meanwhile somebody has removed one of the
// two. "same" is renewed after the restore, so the token of today counts.
func TestTheWayBackGivesATokenAgain(t *testing.T) {
	fill := func(rows ...[3]string) *Store {
		s := New(storetest.DB(t, Parts()...))
		if err := s.db.Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			err := exec(ctx, tx, `insert into sites(kind, web, created_at, counted_from, client) values('github', 'https://github.com', 1, 1, '')`)
			for _, r := range rows {
				if err == nil {
					err = exec(ctx, tx, `insert into connections(key, site, name, api, home, account, account_id, binding, token, shared, revision, created_at) values(?, 1, '', ?, 0, 'me', 1, 1, nullif(?, ''), 1, 1, 1)`, r[0], r[1], r[2])
				}
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	over := func(from, to *Store, hook func(ctx context.Context, today, tx *sqlitestore.Tx) error) {
		t.Helper()
		if err := from.db.Save(t.Context(), func(_ context.Context, today *sqlitestore.Tx) error {
			return to.db.Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error { return hook(ctx, today, tx) })
		}); err != nil {
			t.Fatal(err)
		}
	}
	before := fill([3]string{"same", "https://a", "t1"}, [3]string{"new", "https://a", "t2"}, [3]string{"moved", "https://new", "t3"}, [3]string{"removed", "https://new", "t4"})
	backup := fill([3]string{"same", "https://a", ""}, [3]string{"moved", "https://old", ""}, [3]string{"removed", "https://old", ""})
	over(before, backup, restored)
	if err := backup.db.Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		if err := exec(ctx, tx, `delete from connections where key = 'removed'`); err != nil {
			return err
		}
		return exec(ctx, tx, `update connections set token = 'renewed' where key = 'same'`)
	}); err != nil {
		t.Fatal(err)
	}
	over(backup, before, wentBack)
	all, err := read(t.Context(), before, func(r *sql.Rows) (v [2]string, err error) { err = r.Scan(&v[0], &v[1]); return v, err }, `select key, ifnull(token, '') from connections`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"same": "renewed", "new": "t2", "moved": "t3", "removed": ""}
	for _, v := range all {
		if v[1] != want[v[0]] {
			t.Errorf("after the way back %s has the token %q, want %q", v[0], v[1], want[v[0]])
		}
	}
	if len(all) != len(want) {
		t.Errorf("%d connections, want %d", len(all), len(want))
	}
}
