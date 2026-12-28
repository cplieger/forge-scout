package keep

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/sqlitestore"
)

// ChangedRepositories is the kind of a change of the repositories.
const ChangedRepositories = "repositories"

// RepositoriesOf is how the list of owner's repositories is called in
// [Store.Reads].
func RepositoriesOf(owner string) string { return "repositories " + owner }

// Repositories are those of connection's owners, by owner and path.
func (s *Store) Repositories(ctx context.Context, connection int64) (all []forge.Repo, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, err = repositories(ctx, tx, connection)
		return err
	})
	return all, err
}

func repositories(ctx context.Context, tx *sqlitestore.Tx, connection int64) ([]forge.Repo, error) {
	return sqlitestore.All(ctx, tx, scanRepository, `select r.number, r.ref, r.path, r.default_branch, r.url, r.archived, r.fork, r.private, o.owner, o.push
		from repository_owners o join repositories r on r.site = o.site and r.number = o.number
		where o.connection = ? order by o.owner, r.path`, connection)
}

func scanRepository(r *sql.Rows) (v forge.Repo, err error) {
	err = r.Scan(&v.ForgeID, &v.Ref, &v.Path, &v.DefaultBranch, &v.URL, &v.Archived, &v.Fork, &v.Private, &v.Owner, &v.Push)
	return v, err
}

// SaveRepositories writes what an owner's list, asked for at asked, told
// connection. A repository with a new name or owner keeps its number, and its
// items follow it. Where the list was never read whole before, what its
// repositories' runs show is not news.
func (s *Store) SaveRepositories(ctx context.Context, site, connection int64, owner string, asked time.Time, read []forge.Repo) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		known, err := repositories(ctx, tx, connection)
		if err != nil {
			return err
		}
		changed, err := saveList(ctx, tx, site, connection, owner, asked, known, read)
		if err != nil || !changed {
			return err
		}
		_, err = tx.Changed(ctx, ChangedRepositories)
		return err
	})
}

// KeepRepositories ends connection's repositories that are not among those
// numbered here, all that its owners' lists hold, each read whole.
func (s *Store) KeepRepositories(ctx context.Context, site, connection int64, numbers map[int64]bool) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		known, err := repositories(ctx, tx, connection)
		if err != nil {
			return err
		}
		gone := slices.DeleteFunc(known, func(r forge.Repo) bool { return numbers[r.ForgeID] })
		for i := range gone {
			if failed := dropRepository(ctx, tx, site, connection, gone[i].ForgeID); failed != nil {
				return failed
			}
		}
		if len(gone) > 0 {
			_, err = tx.Changed(ctx, ChangedRepositories)
		}
		return err
	})
}

// saveList writes what of read differs from known.
func saveList(ctx context.Context, tx *sqlitestore.Tx, site, connection int64, owner string, asked time.Time, known, read []forge.Repo) (changed bool, _ error) {
	for i := range read {
		if slices.Contains(known, read[i]) {
			continue
		}
		changed = true
		if err := saveRepository(ctx, tx, site, connection, owner, asked, &read[i]); err != nil {
			return false, err
		}
	}
	return changed, nil
}

func saveRepository(ctx context.Context, tx *sqlitestore.Tx, site, connection int64, owner string, asked time.Time, r *forge.Repo) error {
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{
			`insert into repositories(site, number, ref, path, default_branch, url, archived, fork, private, asked_at) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			on conflict(site, number) do update set ref = excluded.ref, path = excluded.path, default_branch = excluded.default_branch, url = excluded.url,
				archived = excluded.archived, fork = excluded.fork, private = excluded.private, asked_at = excluded.asked_at
			where excluded.asked_at >= asked_at`,
			[]any{site, r.ForgeID, r.Ref, r.Path, r.DefaultBranch, r.URL, r.Archived, r.Fork, r.Private, asked.UnixMilli()},
		},
		{`insert into repository_owners(connection, site, number, owner, push, quiet) values(?1, ?2, ?3, ?4, ?5,
				not exists(select 1 from reads where connection = ?1 and list = ?6 and first_whole_at is not null))
			on conflict(connection, number) do update set owner = excluded.owner, push = excluded.push`, []any{connection, site, r.ForgeID, owner, r.Push, RepositoriesOf(owner)}},
		// An item its new address already has is the same one, read since.
		{`delete from items where site = ?1 and repo_number = ?2 and repo_ref <> ?3
			and exists(select 1 from items n where n.site = ?1 and n.repo_ref = ?3 and n.kind = items.kind and n.number = items.number)`, []any{site, r.ForgeID, r.Ref}},
		{`update items set repo_ref = ?3, repo = ?4 where site = ?1 and repo_number = ?2 and repo_ref <> ?3`, []any{site, r.ForgeID, r.Ref, r.Path}},
		{`update items set repo_number = ?2 where site = ?1 and repo_ref = ?3 and repo_number = 0`, []any{site, r.ForgeID, r.Ref}},
	} {
		if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
			return err
		}
	}
	return nil
}

func dropRepository(ctx context.Context, tx *sqlitestore.Tx, site, connection, number int64) error {
	if _, err := tx.ExecContext(ctx, `delete from repository_owners where connection = ? and number = ?`, connection, number); err != nil {
		return err
	}
	for _, q := range []string{
		`delete from repositories where site = ?1 and number = ?2 and not exists(select 1 from repository_owners where site = ?1 and number = ?2)`,
		`delete from workflow_off_since where site = ?1 and repository = ?2 and not exists(select 1 from repositories where site = ?1 and number = ?2)`,
	} {
		if _, err := tx.ExecContext(ctx, q, site, number); err != nil {
			return err
		}
	}
	return nil
}

// Read is how far a list got: when it was last asked for, when it was first
// and last read whole, and what cut it last, empty for nothing.
type Read struct {
	// Since is from when changes are asked for, by the site's clock, for the
	// list that [Store.SaveSince] writes alone.
	Since      time.Time
	Asked      time.Time
	FirstWhole time.Time
	Whole      time.Time
	Cut        string
}

// Reads are connection's lists by name.
func (s *Store) Reads(ctx context.Context, connection int64) (map[string]Read, error) {
	reads := map[string]Read{}
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
			var name string
			var v Read
			var asked, first, whole, since sql.NullInt64
			if err := r.Scan(&name, &asked, &first, &whole, &v.Cut, &since); err != nil {
				return err
			}
			v.Asked, v.FirstWhole, v.Whole, v.Since = timeOf(asked), timeOf(first), timeOf(whole), timeOf(since)
			reads[name] = v
			return nil
		}, `select list, asked_at, first_whole_at, whole_at, cut, since_at from reads where connection = ?`, connection)
	})
	return reads, err
}

// SaveRead writes how a list ended that was asked for at asked: read whole or
// not, and what it lacks for all that, empty for nothing.
func (s *Store) SaveRead(ctx context.Context, connection int64, list string, asked time.Time, whole bool, cut string) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		at := sql.NullInt64{Int64: asked.UnixMilli(), Valid: whole}
		_, err := tx.ExecContext(ctx, `insert into reads(connection, list, asked_at, first_whole_at, whole_at, cut) values(?1, ?2, ?3, ?4, ?4, ?5)
			on conflict(connection, list) do update set asked_at = excluded.asked_at, first_whole_at = coalesce(first_whole_at, excluded.first_whole_at),
				whole_at = coalesce(excluded.whole_at, whole_at), cut = excluded.cut
			where excluded.asked_at >= asked_at`, connection, list, asked.UnixMilli(), at, cut)
		return err
	})
}

// Changes is the name of the read that says from when changes are asked for.
const Changes = "changes"

// SaveSince sets from when connection asks for changes.
func (s *Store) SaveSince(ctx context.Context, connection int64, asked, since time.Time) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, `insert into reads(connection, list, asked_at, cut, since_at) values(?, ?, ?, '', ?)
			on conflict(connection, list) do update set asked_at = excluded.asked_at, since_at = excluded.since_at`,
			connection, Changes, asked.UnixMilli(), since.UnixMilli())
		return err
	})
}
