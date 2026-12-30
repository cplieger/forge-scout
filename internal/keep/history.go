package keep

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/sqlitestore"
)

// ChangedHistory is the kind of a change of what was counted.
const ChangedHistory = "history"

const (
	// HistoryLife is how long the statistics keep what they count.
	HistoryLife = 90 * 24 * time.Hour
	// historyEnds is when it goes. The first of so many days in some time zone began up
	// to a day and an hour earlier.
	historyEnds = HistoryLife + 25*time.Hour
	// FirstDays is how far back the first reading of a repository's runs goes.
	FirstDays = 8
	// countEvery is how often a count is kept. A day begins at a quarter of an hour in
	// every time zone.
	countEvery = 15 * time.Minute
)

// beganAt is when a run r counts as started.
const beganAt = `coalesce(r.started_at, r.created_at, r.asked_at)`

// countRun keeps of the stored run r, where it has ended, what the statistics count,
// for longer than the run itself. While it runs once more it counts as before.
func countRun(ctx context.Context, tx *sqlitestore.Tx, site, repository, id int64) error {
	return exec(ctx, tx, `insert into counted_runs(site, repository, id, started_at, verdict, judges)
		select r.site, r.repository, r.id, `+beganAt+`, r.verdict, r.started_by = 'other' and (r.version = 1 or r.branch = p.default_branch)
		from runs r join repositories p on p.site = r.site and p.number = r.repository where r.site = ? and r.repository = ? and r.id = ? and r.verdict <> 'pending'
		on conflict(site, repository, id) do update set started_at = excluded.started_at, verdict = excluded.verdict, judges = excluded.judges`, site, repository, id)
}

// Tally is how many runs of a repository that began in one stretch of time ended the
// same way.
type Tally struct {
	Web, Repo string
	Verdict   forge.Verdict
	// Stretch is its number.
	Stretch, Runs int
	// Judges says that they ran on the default branch or for a version.
	Judges bool
}

// Tallies counts the ended runs that began in each of the stretches between two of
// bounds, which are in order.
func (s *Store) Tallies(ctx context.Context, bounds []time.Time) (all []Tally, _ error) {
	if len(bounds) < 2 {
		return nil, nil
	}
	args := make([]any, 0, 3*(len(bounds)-1))
	for i := range len(bounds) - 1 {
		args = append(args, i, bounds[i].UnixMilli(), bounds[i+1].UnixMilli())
	}
	type name struct{ web, repo string }
	names := map[[2]int64]name{}
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return errors.Join(
			sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
				var at [2]int64
				var n name
				failed := r.Scan(&at[0], &at[1], &n.web, &n.repo)
				names[at] = n
				return failed
			}, `select p.site, p.number, s.web, p.path from counted_repositories p join sites s on s.id = p.site`),
			sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
				var t Tally
				var at [2]int64
				failed := r.Scan(&t.Stretch, &at[0], &at[1], &t.Verdict, &t.Judges, &t.Runs)
				t.Web, t.Repo = names[at].web, names[at].repo
				all = append(all, t)
				return failed
			}, `with stretches(n, begins, ends) as (values `+strings.Repeat("(?, ?, ?), ", len(bounds)-2)+`(?, ?, ?))
				select t.n, h.site, h.repository, h.verdict, h.judges, count(*) from stretches t cross join counted_runs h on h.started_at >= t.begins and h.started_at < t.ends
				group by t.n, h.site, h.repository, h.verdict, h.judges`, args...),
		)
	})
	return all, err
}

// OpenCount is how much was open at a site.
type OpenCount struct {
	At                     time.Time
	Web                    string
	Site                   int64
	Pulls, Issues, Waiting int
}

// SaveOpen keeps c as the count of the quarter of an hour it is from, whose last one
// stays.
func (s *Store) SaveOpen(ctx context.Context, c *OpenCount) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		res, err := tx.ExecContext(ctx, `insert into open_counts(site, counted_at, pulls, issues, waiting) values(?, ?, ?, ?, ?)
			on conflict(site, counted_at) do update set pulls = excluded.pulls, issues = excluded.issues, waiting = excluded.waiting
			where (pulls, issues, waiting) is not (excluded.pulls, excluded.issues, excluded.waiting)`,
			c.Site, c.At.Truncate(countEvery).UnixMilli(), c.Pulls, c.Issues, c.Waiting)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return errors.Join(
			exec(ctx, tx, `delete from open_counts where counted_at < ?`, c.At.Add(-historyEnds).UnixMilli()),
			changed(ctx, tx, ChangedHistory),
		)
	})
}

// OpenCounts are the counts since a time with the last one of each site before it, the
// oldest first.
func (s *Store) OpenCounts(ctx context.Context, since time.Time) ([]OpenCount, error) {
	return read(ctx, s, func(r *sql.Rows) (c OpenCount, err error) {
		var at int64
		err = r.Scan(&c.Site, &c.Web, &at, &c.Pulls, &c.Issues, &c.Waiting)
		c.At = time.UnixMilli(at).UTC()
		return c, err
	}, `select c.site, s.web, c.counted_at, c.pulls, c.issues, c.waiting from sites s join open_counts c on c.site = s.id
		and c.counted_at >= coalesce((select max(b.counted_at) from open_counts b where b.site = s.id and b.counted_at < ?1), ?1) order by c.counted_at, c.site`, since.UnixMilli())
}

// CountedFrom is since when each site's runs are counted, by its address: the first
// reading went that far back when somebody connected it first.
func (s *Store) CountedFrom(ctx context.Context) (map[string]time.Time, error) {
	from := map[string]time.Time{}
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
			var web string
			var made int64
			err := r.Scan(&web, &made)
			from[web] = RunsFrom(time.UnixMilli(made))
			return err
		}, `select web, created_at from sites`)
	})
	return from, err
}

// RunsFrom is where the first reading of runs begins that happens at now.
func RunsFrom(now time.Time) time.Time {
	return now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -FirstDays)
}
