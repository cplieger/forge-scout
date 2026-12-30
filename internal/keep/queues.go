package keep

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/sqlitestore"
)

// ChangedQueues is the kind of a change of the merge queues.
const ChangedQueues = "queues"

// lookedAt is how long after the last look at a place its end is still known by time.
const lookedAt = 24 * time.Hour

// QueueOf is how the reading of a repository's queues is called.
func QueueOf(ref string) string { return "queue " + ref }

// InQueues are the open pull requests that connection sees and that are merged through a
// queue, with those that stood in one when it looked last.
func (s *Store) InQueues(ctx context.Context, connection int64) (all []forge.InQueue, err error) {
	const read = ` and coalesce(r.archived + r.left_out, 0) = 0`
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
			var v forge.Repo
			var number, from int
			failed := r.Scan(&v.ForgeID, &v.Ref, &v.Path, &number, &from)
			n := len(all) - 1
			if n < 0 || all[n].Repo.ForgeID != v.ForgeID {
				all, n = append(all, forge.InQueue{Repo: v}), n+1
			}
			if !slices.Contains(all[n].Numbers, number) {
				all[n].Numbers = append(all[n].Numbers, number)
			}
			return failed
		}, `select i.repo_number, i.repo_ref, i.repo, i.number, 0 from items i join kept k on k.item = i.id left join repositories r on r.site = i.site and r.number = i.repo_number
				where k.connection = ?1 and k.lost_at is null and i.kind = 'pull_request' and i.by_queue = 1 and i.repo_number > 0`+read+`
			union all select q.repository, q.ref, q.path, q.number, 1 from queue_places q left join repositories r on r.site = q.site and r.number = q.repository
				where q.connection = ?1`+read+`
			order by 1, 5, 4`, connection)
	})
	return all, err
}

// SavePlaces writes where the pull requests of ask stand, as connection was told at
// asked. One that stood in a queue and stands in none any more has left it, merged or
// dropped, and one that the site does not name is no more.
func (s *Store) SavePlaces(ctx context.Context, site, connection int64, asked time.Time, ask *forge.InQueue, rows []forge.Place) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		p := &places{tx: tx, repo: &ask.Repo, site: site, connection: connection, asked: asked.UnixMilli()}
		in := map[int]bool{}
		for i := range rows {
			in[rows[i].Number] = rows[i].State != ""
			if err := p.save(ctx, &rows[i]); err != nil {
				return err
			}
		}
		for _, n := range ask.Numbers {
			if !in[n] {
				p.do(ctx, &p.moved, `delete from queue_places where site = ?1 and repository = ?2 and number = ?3 and asked_at <= ?4`, n, p.asked)
			}
		}
		if p.err != nil || p.moved+p.told == 0 {
			return p.err
		}
		if p.moved > 0 {
			return changed(ctx, tx, ChangedQueues, ChangedPulls)
		}
		return changed(ctx, tx, ChangedPulls)
	})
}

// places writes what was told of one repository at asked.
type places struct {
	tx   *sqlitestore.Tx
	repo *forge.Repo
	// err is the first, after which nothing more is written.
	err                     error
	site, connection, asked int64
	// moved is how many places are other ones, and told of how many pull requests
	// whether they stand in a queue.
	moved, told int64
}

// do writes with the site as ?1 and the repository as ?2, and adds to sum how much that
// changed.
func (p *places) do(ctx context.Context, sum *int64, query string, args ...any) {
	if p.err != nil {
		return
	}
	res, err := p.tx.ExecContext(ctx, query, append([]any{p.site, p.repo.ForgeID}, args...)...)
	if err == nil {
		var n int64
		n, err = res.RowsAffected()
		*sum += n
	}
	p.err = err
}

func (p *places) save(ctx context.Context, v *forge.Place) error {
	p.do(ctx, &p.told, `update items set queued = ?4 where site = ?1 and repo_number = ?2 and kind = 'pull_request' and number = ?3 and queued <> ?4 and asked_at <= ?5`,
		v.Number, forge.KnownOf(v.State != ""), p.asked)
	if v.State == "" {
		p.do(ctx, &p.moved, `insert into queue_departures(site, repository, path, number, branch, head, merged, entered_at, left_at)
			select site, repository, path, number, branch, head, ?4, entered_at, ?5 from queue_places where site = ?1 and repository = ?2 and number = ?3 and asked_at between ?5 - ?6 and ?5
			on conflict do nothing`, v.Number, v.Merged, p.asked, lookedAt.Milliseconds())
		return p.err
	}
	// Only what a person sees of it is a change.
	p.do(ctx, &p.moved, `insert into queue_places(site, repository, number, connection, ref, path, branch, state, position, entered_at, entered_by, merges_in, head, asked_at)
		values(?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, coalesce((select head from items where site = ?1 and repo_number = ?2 and kind = 'pull_request' and number = ?3), ''), ?13)
		on conflict do update set branch = excluded.branch, state = excluded.state, position = excluded.position, entered_at = excluded.entered_at, entered_by = excluded.entered_by,
			merges_in = excluded.merges_in, head = excluded.head
		where excluded.asked_at >= asked_at and (branch, state, position, entered_at, entered_by, merges_in, head) is not
			(excluded.branch, excluded.state, excluded.position, excluded.entered_at, excluded.entered_by, excluded.merges_in, excluded.head)`,
		v.Number, p.connection, p.repo.Ref, p.repo.Path, v.Branch, v.State, v.Position, v.Entered.UnixMilli(), v.By,
		sql.NullInt64{Int64: v.MergesIn.Milliseconds(), Valid: v.MergesIn > 0}, p.asked)
	var looked int64
	p.do(ctx, &looked, `update queue_places set asked_at = ?4, connection = ?5, ref = ?6, path = ?7 where site = ?1 and repository = ?2 and number = ?3 and asked_at <= ?4`,
		v.Number, p.asked, p.connection, p.repo.Ref, p.repo.Path)
	return p.err
}

// ListedPlace is a pull request in a queue.
type ListedPlace struct {
	At
	forge.Place
}

// Departure is a pull request that left its queue.
type Departure struct {
	At
	Entered, Left time.Time
	Branch        string
	Number        int
	Merged        bool
}

// Queues are the pull requests in a queue, the next to merge first, and those that left
// one since since, the first of them first.
func (s *Store) Queues(ctx context.Context, since time.Time) (in []ListedPlace, left []Departure, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return errors.Join(
			sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
				var v ListedPlace
				var entered, mergesIn sql.NullInt64
				failed := r.Scan(&v.Site, &v.Web, &v.Repo, &v.Number, &v.Branch, &v.State, &v.Position, &entered, &v.By, &mergesIn)
				v.Entered, v.MergesIn = timeOf(entered), time.Duration(mergesIn.Int64)*time.Millisecond
				in = append(in, v)
				return failed
			}, `select q.site, s.web, coalesce(p.path, q.path), q.number, q.branch, q.state, q.position, q.entered_at, q.entered_by, q.merges_in
				from queue_places q join sites s on s.id = q.site left join repositories p on p.site = q.site and p.number = q.repository
				where coalesce(p.archived + p.left_out, 0) = 0 order by q.site, q.repository, q.branch, q.position = 0, q.position, q.entered_at, q.number`),
			sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
				var v Departure
				var entered, gone sql.NullInt64
				failed := r.Scan(&v.Site, &v.Web, &v.Repo, &v.Number, &v.Branch, &v.Merged, &entered, &gone)
				v.Entered, v.Left = timeOf(entered), timeOf(gone)
				left = append(left, v)
				return failed
			}, `select d.site, s.web, coalesce(p.path, d.path), d.number, d.branch, d.merged, d.entered_at, d.left_at
				from queue_departures d join sites s on s.id = d.site left join counted_repositories p on p.site = d.site and p.number = d.repository
				where d.left_at >= ? order by d.left_at, d.id`, since.UnixMilli()),
		)
	})
	return in, left, err
}
