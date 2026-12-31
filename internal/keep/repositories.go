package keep

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/sqlitestore"
)

// ChangedRepositories is the kind of a change of the repositories.
const ChangedRepositories = "repositories"

// DaysOfRuns is how the last days of all runs are called, which are read once a
// day.
const DaysOfRuns = "days of runs"

// RepositoriesOf is how the list of owner's repositories is called in
// [Store.Reads].
func RepositoriesOf(owner string) string { return "repositories " + owner }

// RunsOf is how the list of a repository's runs is called.
func RunsOf(ref string) string { return "runs " + ref }

// WorkflowsOf is how the list of a repository's workflows is called.
func WorkflowsOf(ref string) string { return "workflows " + ref }

// OwnersList is how the list of an owner's open items of one kind is called.
func OwnersList(kind forge.Kind, owner string) string { return string(kind) + " owner " + owner }

// RepositorysList is how the list of one repository's open items is called.
func RepositorysList(kind forge.Kind, ref string) string { return string(kind) + " repository " + ref }

// Repositories are those of connection's owners, by owner and path.
func (s *Store) Repositories(ctx context.Context, connection int64) (all []forge.Repo, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, err = repositories(ctx, tx, connection)
		return err
	})
	return all, err
}

func repositories(ctx context.Context, tx *sqlitestore.Tx, connection int64) ([]forge.Repo, error) {
	return sqlitestore.All(ctx, tx, func(r *sql.Rows) (forge.Repo, error) { return scanRepository(r) }, `select r.number, r.ref, r.path, r.default_branch, r.branches, r.methods, r.url, r.archived, r.left_out, r.fork, r.private, o.owner, o.push
		from repository_owners o join repositories r on r.site = o.site and r.number = o.number
		where o.connection = ? order by o.owner, r.path`, connection)
}

// RepositoryAt is a repository by its number at the site, or [ErrNoTarget].
func (s *Store) RepositoryAt(ctx context.Context, site, number int64) (forge.Repo, error) {
	return first(read(ctx, s, func(r *sql.Rows) (forge.Repo, error) { return scanRepository(r) }, `select r.number, r.ref, r.path, r.default_branch, r.branches, r.methods, r.url, r.archived, r.left_out, r.fork, r.private,
			max(o.owner), coalesce(min(nullif(o.push, 0)), 0)
		from repositories r join repository_owners o on o.site = r.site and o.number = r.number where r.site = ? and r.number = ? group by r.number`, site, number))
}

func scanRepository(r *sql.Rows, more ...any) (v forge.Repo, err error) {
	err = r.Scan(append([]any{&v.ForgeID, &v.Ref, &v.Path, &v.DefaultBranch, &v.Branches, &v.Methods, &v.URL, &v.Archived, &v.LeftOut, &v.Fork, &v.Private, &v.Owner, &v.Push}, more...)...)
	return v, err
}

// SaveRepositories writes what an owner's list, asked for at asked, told
// connection. A repository with a new name or owner keeps its number, and its
// items follow it. Where the list was never read whole before, what its
// repositories' runs show is not news.
func (s *Store) SaveRepositories(ctx context.Context, site, connection int64, owner string, asked time.Time, read []forge.Repo) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		if named, err := named(ctx, tx, connection); err != nil || !named(owner) {
			return err // somebody took the owner off while the site answered
		}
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

// named says of an owner whether connection still names them.
func named(ctx context.Context, tx *sqlitestore.Tx, connection int64) (func(owner string) bool, error) {
	owners, err := sqlitestore.All(ctx, tx, func(r *sql.Rows) (o string, err error) {
		err = r.Scan(&o)
		return o, err
	}, `select owner from connection_owners where connection = ?`, connection)
	return func(owner string) bool {
		return slices.ContainsFunc(owners, func(o string) bool { return strings.EqualFold(o, owner) })
	}, err
}

// DropRepositories ends gone for connection, and what was kept of the lists of
// former, owners that are none of its any more.
func (s *Store) DropRepositories(ctx context.Context, site, connection int64, gone []forge.Repo, former []string) error {
	if len(gone)+len(former) == 0 {
		return nil
	}
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		for i := range gone {
			if err := dropRepository(ctx, tx, site, connection, &gone[i]); err != nil {
				return err
			}
		}
		for _, owner := range former {
			if err := dropReads(ctx, tx, connection, RepositoriesOf(owner), OwnersList(forge.KindPullRequest, owner), OwnersList(forge.KindIssue, owner)); err != nil {
				return err
			}
		}
		_, err := tx.Changed(ctx, ChangedRepositories)
		return err
	})
}

func dropReads(ctx context.Context, tx *sqlitestore.Tx, connection int64, lists ...string) error {
	for _, list := range lists {
		if _, err := tx.ExecContext(ctx, `delete from reads where connection = ? and list = ?`, connection, list); err != nil {
			return err
		}
	}
	return nil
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
	if err := hushFindings(ctx, tx, site, r.ForgeID, r.LeftOut); err != nil {
		return err
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{
			`insert into repositories(site, number, ref, path, default_branch, branches, methods, url, archived, left_out, fork, private, asked_at) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			on conflict(site, number) do update set ref = excluded.ref, path = excluded.path, default_branch = excluded.default_branch, methods = excluded.methods, url = excluded.url,
				branches = excluded.branches, chosen_at = iif(branches = excluded.branches and (left_out = 0 or excluded.left_out = 1), chosen_at, excluded.asked_at),
				archived = excluded.archived, left_out = excluded.left_out, fork = excluded.fork, private = excluded.private, asked_at = excluded.asked_at
			where excluded.asked_at >= asked_at`,
			[]any{site, r.ForgeID, r.Ref, r.Path, r.DefaultBranch, r.Branches, r.Methods, r.URL, r.Archived, r.LeftOut, r.Fork, r.Private, asked.UnixMilli()},
		},
		{`insert into counted_repositories(site, number, path) select site, number, path from repositories where site = ? and number = ?
			on conflict(site, number) do update set path = excluded.path where path <> excluded.path`, []any{site, r.ForgeID}},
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

// Choose keeps what a person chose of each repository the store has, from at on: whether to
// read it, by the web address of its site, and which branches count beside the default one.
// Those that come later bring theirs. What was there before is no news.
func (s *Store) Choose(ctx context.Context, unread func(site string, r *forge.Repo) bool, branches func(path string) []string, at time.Time) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		type row struct {
			forge.Repo
			web  string
			site int64
		}
		all, err := sqlitestore.All(ctx, tx, func(r *sql.Rows) (v row, err error) {
			return v, r.Scan(&v.site, &v.web, &v.ForgeID, &v.Path, &v.Branches, &v.LeftOut, &v.Fork, &v.Private)
		}, `select r.site, s.web, r.number, r.path, r.branches, r.left_out, r.fork, r.private from repositories r join sites s on s.id = r.site`)
		if err != nil {
			return err
		}
		for i := range all {
			v := &all[i]
			out, names := v.LeftOut, v.Branches
			if unread != nil {
				out = unread(v.web, &v.Repo)
			}
			if branches != nil {
				names = strings.Join(branches(v.Path), "\n")
			}
			if out == v.LeftOut && names == v.Branches {
				continue
			}
			err = errors.Join(err, hushFindings(ctx, tx, v.site, v.ForgeID, out),
				exec(ctx, tx, `update repositories set branches = ?1, left_out = ?2, chosen_at = iif(branches <> ?1 or left_out = 1 and ?2 = 0, ?3, chosen_at) where site = ?4 and number = ?5`,
					names, out, at.UnixMilli(), v.site, v.ForgeID))
		}
		return err
	})
}

// hushFindings has the findings of a repository that nobody wanted to read be no news, now
// that somebody does.
func hushFindings(ctx context.Context, tx *sqlitestore.Tx, site, repository int64, leftOut bool) error {
	if leftOut {
		return nil
	}
	return exec(ctx, tx, `update findings set quiet = 1 where site = ?1 and repository = ?2 and exists(select 1 from repositories where site = ?1 and number = ?2 and left_out = 1)`, site, repository)
}

func dropRepository(ctx context.Context, tx *sqlitestore.Tx, site, connection int64, r *forge.Repo) error {
	if _, err := tx.ExecContext(ctx, `delete from repository_owners where connection = ? and number = ?`, connection, r.ForgeID); err != nil {
		return err
	}
	lists := []string{RunsOf(r.Ref), WorkflowsOf(r.Ref), RepositorysList(forge.KindPullRequest, r.Ref), RepositorysList(forge.KindIssue, r.Ref)}
	for _, kind := range forge.FindingKinds {
		lists = append(lists, FindingsOf(kind, r.Ref))
	}
	if err := dropReads(ctx, tx, connection, lists...); err != nil {
		return err
	}
	for _, q := range []string{
		`delete from repositories where site = ?1 and number = ?2 and not exists(select 1 from repository_owners where site = ?1 and number = ?2)`,
		`delete from workflow_off_since where site = ?1 and repository = ?2 and not exists(select 1 from repositories where site = ?1 and number = ?2)`,
		`delete from queue_places where site = ?1 and repository = ?2 and not exists(select 1 from repositories where site = ?1 and number = ?2)`,
	} {
		if _, err := tx.ExecContext(ctx, q, site, r.ForgeID); err != nil {
			return err
		}
	}
	return nil
}

// Read is how far a list got: when it was last asked for, when it was first
// and last read whole, and what cut it last, empty for nothing.
type Read struct {
	// Since is from when on the list asks for what changed, by the site's clock.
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

// SaveSince sets from when on each of connection's lists, which were read
// before, asks for what changed.
func (s *Store) SaveSince(ctx context.Context, connection int64, since map[string]time.Time) error {
	if len(since) == 0 {
		return nil
	}
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		for list, at := range since {
			if _, err := tx.ExecContext(ctx, `update reads set since_at = ? where connection = ? and list = ?`, at.UnixMilli(), connection, list); err != nil {
				return err
			}
		}
		return nil
	})
}
