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

// ChangedHistory is the kind of a change of what was counted.
const ChangedHistory = "history"

// HistoryLife is how long the statistics keep what they count.
const HistoryLife = 90 * 24 * time.Hour

// beganAt is when a run r counts as started.
const beganAt = `coalesce(r.started_at, r.created_at, r.asked_at)`

// judges is 1 for a run r of a repository p that judges its default branch or a
// version.
const judges = `(r.started_by = 'other' and (r.version = 1 or r.branch = p.default_branch))`

// putAway takes the runs r that where names out of what is judged, and keeps of
// those that ended what the statistics count. A run is in one of the two tables.
func putAway(ctx context.Context, tx *sqlitestore.Tx, where string, args ...any) error {
	const from = ` from runs r join repositories p on p.site = r.site and p.number = r.repository where r.verdict <> 'pending' and (`
	return errors.Join(
		exec(ctx, tx, `insert or replace into past_runs(site, repository, id, started_at, verdict, judges) select r.site, r.repository, r.id, `+beganAt+`, r.verdict, `+judges+from+where+`)`, args...),
		exec(ctx, tx, `insert or replace into past_repositories(site, number, path) select distinct p.site, p.number, p.path`+from+where+`)`, args...),
		exec(ctx, tx, `delete from runs as r where `+where, args...),
	)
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

// counted is what of a run is counted by.
type counted struct {
	verdict          forge.Verdict
	stretch          int
	site, repository int64
	judges           bool
}

// Tallies counts the ended runs that began in each of the stretches between two of
// bounds, which are in order.
func (s *Store) Tallies(ctx context.Context, bounds []time.Time) ([]Tally, error) {
	if len(bounds) < 2 {
		return nil, nil
	}
	args := make([]any, 0, 3*(len(bounds)-1))
	for i := range len(bounds) - 1 {
		args = append(args, i, bounds[i].UnixMilli(), bounds[i+1].UnixMilli())
	}
	type name struct{ web, repo string }
	names, sum := map[[2]int64]name{}, map[counted]int{}
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return errors.Join(
			sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
				var c counted
				var n int
				err := r.Scan(&c.stretch, &c.site, &c.repository, &c.verdict, &c.judges, &n)
				sum[c] += n
				return err
			}, `with stretches(n, begins, ends) as (values `+strings.Repeat("(?, ?, ?), ", len(bounds)-2)+`(?, ?, ?))
				select t.n, h.site, h.repository, h.verdict, h.judges, count(*) from stretches t cross join past_runs h on h.started_at >= t.begins and h.started_at < t.ends
				group by t.n, h.site, h.repository, h.verdict, h.judges`, args...),
			sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
				var c counted
				var ms int64
				if err := r.Scan(&c.site, &c.repository, &ms, &c.verdict, &c.judges); err != nil {
					return err
				}
				// The last bound that is not after it.
				after, _ := slices.BinarySearchFunc(bounds, time.UnixMilli(ms+1), time.Time.Compare)
				if c.stretch = after - 1; c.stretch >= 0 && c.stretch < len(bounds)-1 {
					sum[c]++
				}
				return nil
			}, `select r.site, r.repository, `+beganAt+`, r.verdict, `+judges+` from runs r join repositories p on p.site = r.site and p.number = r.repository where r.verdict <> 'pending'`),
			sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
				var at [2]int64
				var n name
				err := r.Scan(&at[0], &at[1], &n.web, &n.repo)
				names[at] = n
				return err
			}, `select h.site, h.number, s.web, coalesce(p.path, h.path) from past_repositories h join sites s on s.id = h.site left join repositories p on p.site = h.site and p.number = h.number
				union select p.site, p.number, s.web, p.path from repositories p join sites s on s.id = p.site`),
		)
	})
	all := make([]Tally, 0, len(sum))
	for c, n := range sum {
		of := names[[2]int64{c.site, c.repository}]
		all = append(all, Tally{Web: of.web, Repo: of.repo, Verdict: c.verdict, Stretch: c.stretch, Runs: n, Judges: c.judges})
	}
	return all, err
}

// OpenCount is how much was open at a site.
type OpenCount struct {
	At                     time.Time
	Web                    string
	Site                   int64
	Pulls, Issues, Waiting int
}

// SaveOpen keeps c as the count of the hour it is from: the last one of an hour
// stays.
func (s *Store) SaveOpen(ctx context.Context, c *OpenCount) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		res, err := tx.ExecContext(ctx, `insert into open_counts(site, hour_at, pulls, issues, waiting) values(?, ?, ?, ?, ?)
			on conflict(site, hour_at) do update set pulls = excluded.pulls, issues = excluded.issues, waiting = excluded.waiting
			where (pulls, issues, waiting) is not (excluded.pulls, excluded.issues, excluded.waiting)`,
			c.Site, c.At.Truncate(time.Hour).UnixMilli(), c.Pulls, c.Issues, c.Waiting)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return errors.Join(
			exec(ctx, tx, `delete from open_counts where hour_at < ?`, c.At.Add(-HistoryLife).UnixMilli()),
			changed(ctx, tx, ChangedHistory),
		)
	})
}

// OpenCounts are the counts since a time, the oldest first.
func (s *Store) OpenCounts(ctx context.Context, since time.Time) ([]OpenCount, error) {
	return read(ctx, s, func(r *sql.Rows) (c OpenCount, err error) {
		var hour int64
		err = r.Scan(&c.Site, &c.Web, &hour, &c.Pulls, &c.Issues, &c.Waiting)
		c.At = time.UnixMilli(hour).UTC()
		return c, err
	}, `select c.site, s.web, c.hour_at, c.pulls, c.issues, c.waiting from open_counts c join sites s on s.id = c.site where c.hour_at >= ? order by c.hour_at, c.site`, since.UnixMilli())
}
