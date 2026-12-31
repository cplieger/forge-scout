package keep

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/settingsapi"
)

// ChangedHistory is the kind of a change of what was counted.
const ChangedHistory = "history"

const (
	// zones is how much earlier the first of so many days began in some time zone.
	zones = 25 * time.Hour
	// FirstDays is how far back the first reading of a repository's runs goes.
	FirstDays = 8
	// countEvery is how often a count is kept. A day begins at a quarter of an hour in
	// every time zone.
	countEvery = 15 * time.Minute
)

// beganAt is when a run r counts as started.
const beganAt = `coalesce(r.started_at, r.created_at, r.asked_at)`

// KeepHistory sets how long the statistics keep what they count. Until then nothing of
// it is dropped.
func (s *Store) KeepHistory(d time.Duration) { s.history.Store(int64(d)) }

// History is how long that is, 0 while nobody has said.
func (s *Store) History() time.Duration { return time.Duration(s.history.Load()) }

// historyFrom is from when on it is kept at now, 0 for all of it.
func (s *Store) historyFrom(ctx context.Context, tx *sqlitestore.Tx, now time.Time) (int64, error) {
	if s.History() == 0 {
		return 0, nil
	}
	return spared(ctx, tx, now.Add(-s.History()-zones))
}

// spared is from, or 0 for a day after somebody has chosen fewer days: whoever has typed the
// wrong number can set it right.
func spared(ctx context.Context, tx *sqlitestore.Tx, from time.Time) (int64, error) {
	shortened, err := settingsapi.SparedBefore(ctx, tx, "history")
	if err != nil || !shortened.IsZero() {
		return 0, err
	}
	return from.UnixMilli(), nil
}

// Lost counts what goes by a history or a log of so many days once that day is over.
func Lost(ctx context.Context, q sqlitestore.Queryer, log bool, days int) (settingsapi.Loss, error) {
	from, table, at := time.Now().Add(settingsapi.SpareTime-time.Duration(days)*24*time.Hour), "actions", "began_at"
	if !log {
		from, table, at = from.Add(-zones), "counted_runs", "started_at"
	}
	l, _, err := sqlitestore.One(ctx, q, func(r *sql.Rows) (l settingsapi.Loss, err error) {
		var oldest sql.NullInt64
		err = r.Scan(&l.Count, &oldest)
		l.OldestAt = timeOf(oldest)
		return l, err
	}, `select count(*), min(`+at+`) from `+table+` where `+at+` < ?`, from.UnixMilli())
	return l, err
}

// countRun keeps of the stored run v, where it has ended, what the statistics count,
// for longer than the run itself. While it runs once more it counts as before. One
// that failed before and passes now is repaired.
func countRun(ctx context.Context, tx *sqlitestore.Tx, site int64, v *forge.Run) error {
	if v.Verdict == forge.VerdictPending {
		return nil
	}
	if err := exec(ctx, tx, `insert into counted_workflows(site, repository, path, name) values(?, ?, ?, ?)
		on conflict(site, repository, path) do update set name = excluded.name where name <> excluded.name`, site, v.RepoID, v.Workflow, v.Name); err != nil {
		return err
	}
	return exec(ctx, tx, `insert into counted_runs(site, repository, id, started_at, verdict, judges, workflow, took_ms, repaired)
		select r.site, r.repository, r.id, `+beganAt+`, r.verdict, `+ownStart+` and (r.version = 1 or r.branch = p.default_branch), w.id, nullif(?, 0), 0
		from runs r join repositories p on p.site = r.site and p.number = r.repository join counted_workflows w on w.site = r.site and w.repository = r.repository and w.path = r.workflow
		where r.site = ? and r.repository = ? and r.id = ?
		on conflict(site, repository, id) do update set started_at = excluded.started_at, verdict = excluded.verdict, judges = excluded.judges, workflow = excluded.workflow,
			took_ms = excluded.took_ms, repaired = excluded.verdict = 'passing' and (verdict = 'failing' or repaired and verdict = 'passing')`,
		v.Took.Milliseconds(), site, v.RepoID, v.ID)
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

// Times are how long the runs of a workflow took that ran on the default branch or for a
// version, those of which the site says it.
type Times struct {
	Web, Repo, Path, Name string
	Runs                  []Time
	// Repaired is how many passed only after they were started again.
	Repaired int
}

// Time is how long a run took that began at At, in milliseconds.
type Time struct{ At, Took int64 }

// RunTimes are the times of the runs that began from from on and before to, by workflow.
func (s *Store) RunTimes(ctx context.Context, from, to time.Time) ([]Times, error) {
	at, all := map[int64]int{}, []Times{}
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return errors.Join(
			sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
				var id int64
				var v Times
				failed := r.Scan(&id, &v.Web, &v.Repo, &v.Path, &v.Name)
				at[id] = len(all)
				all = append(all, v)
				return failed
			}, `select w.id, s.web, p.path, w.path, w.name from counted_workflows w join sites s on s.id = w.site join counted_repositories p on p.site = w.site and p.number = w.repository`),
			sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
				var id int64
				var v Time
				var took sql.NullInt64
				var repaired bool
				failed := r.Scan(&id, &v.At, &took, &repaired)
				i, known := at[id]
				if !known {
					return failed
				}
				if repaired {
					all[i].Repaired++
				}
				if v.Took = took.Int64; took.Valid {
					all[i].Runs = append(all[i].Runs, v)
				}
				return failed
			}, `select workflow, started_at, took_ms, repaired from counted_runs where judges = 1 and started_at >= ? and started_at < ?`, from.UnixMilli(), to.UnixMilli()),
		)
	})
	return all, err
}

// OpenCount is how much was open at a site.
type OpenCount struct {
	At   time.Time
	Web  string
	Site int64
	// Person is 0 for what everybody sees. Another one's count is what they see beyond
	// that, which can be less than nothing: their own request waits for everybody else.
	Person                 int64
	Pulls, Issues, Waiting int
	// PullAges and IssueAges are those of Pulls and Issues that were made in the last 7
	// days, in the last 30 before these, and in the last 90 before these.
	PullAges, IssueAges [3]int
	// Findings are the security findings, by the [Severities].
	Findings [6]int
}

// Severities are how bad a finding can be, in the order of [OpenCount.Findings].
var Severities = [6]forge.Severity{forge.SeverityCritical, forge.SeverityHigh, forge.SeverityMedium, forge.SeverityLow, forge.SeverityInfo, forge.SeverityUnknown}

// openColumns are what counts says, in its order.
var openColumns = []string{"pulls", "issues", "waiting", "pulls_7", "pulls_30", "pulls_90", "issues_7", "issues_30", "issues_90", "critical", "high", "medium", "low", "info", "unknown"}

func (c *OpenCount) counts() []*int {
	p, i, f := &c.PullAges, &c.IssueAges, &c.Findings
	return []*int{&c.Pulls, &c.Issues, &c.Waiting, &p[0], &p[1], &p[2], &i[0], &i[1], &i[2], &f[0], &f[1], &f[2], &f[3], &f[4], &f[5]}
}

// Less takes what o counts away from c.
func (c *OpenCount) Less(o *OpenCount) {
	theirs := o.counts()
	for i, n := range c.counts() {
		*n -= *theirs[i]
	}
}

// after is args with where each of counts is.
func after(counts []*int, args ...any) []any {
	for _, n := range counts {
		args = append(args, n)
	}
	return args
}

// SaveOpen keeps each count as the one of the quarter of an hour it is from, whose last one
// stays, all of them or none.
func (s *Store) SaveOpen(ctx context.Context, counts ...*OpenCount) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
		for _, c := range counts {
			err = errors.Join(err, s.saveOpen(ctx, tx, c))
		}
		return err
	})
}

func (s *Store) saveOpen(ctx context.Context, tx *sqlitestore.Tx, c *OpenCount) error {
	all, now := strings.Join(openColumns, ", "), "excluded."+strings.Join(openColumns, ", excluded.")
	res, err := tx.ExecContext(ctx, `insert into open_counts(site, person, counted_at, `+all+`) values(?, ?, ?`+strings.Repeat(", ?", len(openColumns))+`)
		on conflict(site, person, counted_at) do update set (`+all+`) = (`+now+`) where (`+all+`) is not (`+now+`)`,
		after(c.counts(), c.Site, c.Person, c.At.Truncate(countEvery).UnixMilli())...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	from, err := s.historyFrom(ctx, tx, c.At)
	return errors.Join(err,
		exec(ctx, tx, `delete from open_counts where counted_at < ?`, from),
		changed(ctx, tx, ChangedHistory),
	)
}

// OpenCounts are the counts for everybody and those of person since a time, with the last
// one of each site before it, the oldest first.
func (s *Store) OpenCounts(ctx context.Context, person int64, since time.Time) ([]OpenCount, error) {
	return read(ctx, s, func(r *sql.Rows) (c OpenCount, err error) {
		var at int64
		err = r.Scan(after(c.counts(), &c.Site, &c.Web, &c.Person, &at)...)
		c.At = time.UnixMilli(at).UTC()
		return c, err
	}, `select c.site, s.web, c.person, c.counted_at, c.`+strings.Join(openColumns, ", c.")+` from sites s join open_counts c on c.site = s.id and c.person in (0, ?2)
		and c.counted_at >= coalesce((select max(b.counted_at) from open_counts b where b.site = s.id and b.person = c.person and b.counted_at < ?1), ?1)
		order by c.counted_at, c.site, c.person`, since.UnixMilli(), person)
}

// CountedPeople are those whose last count at site says anything.
func (s *Store) CountedPeople(ctx context.Context, site int64) ([]int64, error) {
	return read(ctx, s, func(r *sql.Rows) (person int64, err error) {
		err = r.Scan(&person)
		return person, err
	}, `select c.person from open_counts c where c.site = ? and c.person <> 0 and (`+strings.Join(openColumns, ", ")+`) is not (0`+strings.Repeat(", 0", len(openColumns)-1)+`)
		and c.counted_at = (select max(b.counted_at) from open_counts b where b.site = c.site and b.person = c.person)`, site)
}

// CountedFrom is since when each site's runs are counted, by its address: from where
// the first reading began, or since what is older was dropped.
func (s *Store) CountedFrom(ctx context.Context) (map[string]time.Time, error) {
	from := map[string]time.Time{}
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
			var web string
			var at int64
			err := r.Scan(&web, &at)
			from[web] = time.UnixMilli(at).UTC()
			return err
		}, `select web, counted_from from sites`)
	})
	return from, err
}

// FirstRuns is where the first reading of the runs at site begins that happens at now:
// some days ago, or where a backup ends that came back, as far as history is kept.
func (s *Store) FirstRuns(ctx context.Context, site int64, now time.Time) (time.Time, error) {
	from := RunsFrom(now)
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		var until sql.NullInt64
		kept, err := s.historyFrom(ctx, tx, now)
		err = errors.Join(err, tx.QueryRowContext(ctx, `select runs_until from sites where id = ?`, site).Scan(&until))
		if at := time.UnixMilli(max(until.Int64, kept)).UTC(); until.Valid && at.Before(from) {
			from = at
		}
		return err
	})
	return from, err
}

// RunsAreRead says that the first reading has caught up with a backup, once every
// connection to the site that somebody is signed in to has made it.
func (s *Store) RunsAreRead(ctx context.Context, site int64) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return exec(ctx, tx, `update sites set runs_until = null where id = ?1 and runs_until is not null and not exists(select 1 from connections c where c.site = ?1 and c.token is not null
			and not exists(select 1 from reads r where r.connection = c.id and r.list = ?2 and r.first_whole_at is not null))`, site, DaysOfRuns)
	})
}

// RunsFrom is where the first reading of runs begins that happens at now.
func RunsFrom(now time.Time) time.Time {
	return now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -FirstDays)
}
