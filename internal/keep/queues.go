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
// queue, with those that stood in one at the last look. GitHub says of one in a stack
// only that it is in one, and its stack can stand in a queue.
func (s *Store) InQueues(ctx context.Context, connection int64) (all []forge.InQueue, err error) {
	const read = ` and coalesce(r.archived + r.left_out, 0) = 0`
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
			var v forge.Repo
			var number int
			var stood bool
			failed := r.Scan(&v.ForgeID, &v.Ref, &v.Path, &number, &stood)
			n := len(all) - 1
			if n < 0 || all[n].Repo.ForgeID != v.ForgeID {
				all, n = append(all, forge.InQueue{Repo: v}), n+1
			}
			if !slices.Contains(all[n].Numbers, number) {
				all[n].Numbers = append(all[n].Numbers, number)
			}
			if stood {
				all[n].Stood = append(all[n].Stood, number)
			}
			return failed
		}, `select i.repo_number, i.repo_ref, i.repo, i.number, 0 from items i join kept k on k.item = i.id left join repositories r on r.site = i.site and r.number = i.repo_number
				join sites s on s.id = i.site
				where k.connection = ?1 and k.lost_at is null and i.kind = 'pull_request' and i.repo_number > 0
					and (i.by_queue = 1 or i.by_queue = 0 and i.head <> '' and s.kind = 'github')`+read+`
			union all select q.repository, q.ref, q.path, q.number, 1 from queue_places q left join repositories r on r.site = q.site and r.number = q.repository
				where (q.connection = ?1 or exists(select 1 from repository_owners o where o.connection = ?1 and o.site = q.site and o.number = q.repository))`+read+`
			order by 1, 5, 4`, connection)
	})
	return all, err
}

// SavePlaces writes where the pull requests of ask stand, as connection was told at
// asked. One that stood in a queue and stands in none any more has left it, merged or
// dropped, and one that the site does not name is no more.
func (s *Store) SavePlaces(ctx context.Context, site, connection int64, asked time.Time, ask *forge.InQueue, rows []forge.Place) error {
	// A train of GitLab comes whole, with what nobody here knows.
	rows = slices.DeleteFunc(slices.Clone(rows), func(p forge.Place) bool { return !slices.Contains(ask.Numbers, p.Number) })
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

// late reports that another connection has looked at pull request number since.
func (p *places) late(ctx context.Context, number int) (since bool) {
	if p.err == nil {
		p.err = p.tx.QueryRowContext(ctx, `select exists(select 1 from queue_places where site = ?1 and repository = ?2 and number = ?3 and asked_at > ?4)
			or exists(select 1 from queue_departures where site = ?1 and repository = ?2 and number = ?3 and left_at > ?4)`, p.site, p.repo.ForgeID, number, p.asked).Scan(&since)
	}
	return since
}

func (p *places) save(ctx context.Context, v *forge.Place) error {
	if p.late(ctx, v.Number) {
		return p.err
	}
	p.do(ctx, &p.told, `update items set queued = ?4 where site = ?1 and repo_number = ?2 and kind = 'pull_request' and number = ?3 and queued <> ?4 and asked_at <= ?5
		and (?4 = 1 or by_queue = 1 or queued = 1)`,
		v.Number, forge.KnownOf(v.State != ""), p.asked)
	// One that joined at another time than it did had left in between.
	entered := sql.NullInt64{Int64: v.Entered.UnixMilli(), Valid: v.State != ""}
	p.do(ctx, &p.moved, `insert into queue_departures(site, repository, path, number, branch, head, merged, entered_at, left_at, person)
		select site, repository, path, number, branch, head, ?4, entered_at, ?5, `+whose+` from queue_places q where site = ?1 and repository = ?2 and number = ?3 and asked_at >= ?5 - ?6 and entered_at is not ?7
		on conflict do nothing`, v.Number, v.Merged, p.asked, lookedAt.Milliseconds(), entered)
	if v.State == "" {
		return p.err
	}
	// Only what a person sees of it is a change.
	p.do(ctx, &p.moved, `insert into queue_places(site, repository, number, connection, ref, path, branch, state, position, entered_at, entered_by, merges_in, head, asked_at)
		values(?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, coalesce((select head from items where site = ?1 and repo_number = ?2 and kind = 'pull_request' and number = ?3), ''), ?13)
		on conflict do update set branch = excluded.branch, state = excluded.state, position = excluded.position, entered_at = excluded.entered_at, entered_by = excluded.entered_by,
			merges_in = excluded.merges_in, head = excluded.head
		where (branch, state, position, entered_at, entered_by, merges_in, head) is not
			(excluded.branch, excluded.state, excluded.position, excluded.entered_at, excluded.entered_by, excluded.merges_in, excluded.head)`,
		v.Number, p.connection, p.repo.Ref, p.repo.Path, v.Branch, v.State, v.Position, v.Entered.UnixMilli(), v.By,
		sql.NullInt64{Int64: v.MergesIn.Milliseconds(), Valid: v.MergesIn > 0}, p.asked)
	var looked int64
	p.do(ctx, &looked, `update queue_places set asked_at = ?4, connection = ?5, ref = ?6, path = ?7 where site = ?1 and repository = ?2 and number = ?3`,
		v.Number, p.asked, p.connection, p.repo.Ref, p.repo.Path)
	return p.err
}

// ListedPlace is a pull request in a queue.
type ListedPlace struct {
	At
	// Asked is when somebody looked last.
	Asked time.Time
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

// whose is who alone sees the place q: nobody where the account that read it is nobody's,
// and everybody, null, in a repository of an owner whom a connection names.
const whose = `iif(exists(select 1 from repository_owners o where o.site = q.site and o.number = q.repository), null,
	(select iif(c.shared, null, ifnull(c.person, 0)) from connections c where c.id = q.connection))`

// Queues are the pull requests in a queue that person sees, the next to merge first, and
// those that left one since since, the first of them first.
func (s *Store) Queues(ctx context.Context, person int64, since time.Time) (in []ListedPlace, left []Departure, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return errors.Join(
			sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
				var v ListedPlace
				var entered, mergesIn, asked sql.NullInt64
				failed := r.Scan(&v.Site, &v.Web, &v.Repo, &v.Number, &v.Branch, &v.State, &v.Position, &entered, &v.By, &mergesIn, &asked)
				v.Entered, v.MergesIn, v.Asked = timeOf(entered), time.Duration(mergesIn.Int64)*time.Millisecond, timeOf(asked)
				in = append(in, v)
				return failed
			}, `select q.site, s.web, coalesce(p.path, q.path), q.number, q.branch, q.state, q.position, q.entered_at, q.entered_by, q.merges_in, q.asked_at
				from queue_places q join sites s on s.id = q.site left join repositories p on p.site = q.site and p.number = q.repository
				where coalesce(p.archived + p.left_out, 0) = 0 and (@person = `+everyone+` or exists(select 1 from repository_owners o where o.site = q.site and o.number = q.repository)
					or exists(select 1 from items i join kept k on k.item = i.id join connections c on c.id = k.connection
						where i.site = q.site and i.repo_number = q.repository and i.kind = 'pull_request' and i.number = q.number and `+shown+`)) order by q.site, q.repository, q.branch, q.position = 0, q.position, q.entered_at, q.number`, sql.Named("person", person)),
			sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
				var v Departure
				var entered, gone sql.NullInt64
				failed := r.Scan(&v.Site, &v.Web, &v.Repo, &v.Number, &v.Branch, &v.Merged, &entered, &gone)
				v.Entered, v.Left = timeOf(entered), timeOf(gone)
				left = append(left, v)
				return failed
			}, `select d.site, s.web, coalesce(p.path, d.path), d.number, d.branch, d.merged, d.entered_at, d.left_at
				from queue_departures d join sites s on s.id = d.site left join counted_repositories p on p.site = d.site and p.number = d.repository
				where d.left_at >= ?1 and (d.person is null or d.person = @person or @person = `+everyone+`) order by d.left_at, d.id`, since.UnixMilli(), sql.Named("person", person)),
		)
	})
	return in, left, err
}
