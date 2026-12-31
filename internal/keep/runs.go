package keep

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
)

// ChangedRuns is the kind of a change of the runs.
const ChangedRuns = "runs"

// runsASave is how many runs one save writes, so that a person's save never
// waits for all of them.
const runsASave = 1000

const runColumns = `r.repository, r.id, r.number, r.workflow, r.name, r.branch, r.head, r.url, r.started_by, r.verdict, r.waiting, r.created_at, r.started_at, ifnull(r.took_ms, 0), r.judged, r.judged_at`

// keptRun is a run as it is stored: its newest attempt, and the one before it that
// passed or failed where the newest did neither.
type keptRun struct {
	judged *forge.Run
	run    forge.Run
}

func scanRun(r *sql.Rows, more ...any) (v keptRun, err error) {
	var created, started, judgedAt sql.NullInt64
	var judged forge.Verdict
	var took int64
	n := &v.run
	err = r.Scan(append([]any{&n.RepoID, &n.ID, &n.Number, &n.Workflow, &n.Name, &n.Branch, &n.Head, &n.URL, &n.Trigger, &n.Verdict, &n.Waiting, &created, &started, &took, &judged, &judgedAt}, more...)...)
	n.Created, n.Started, n.Took = timeOf(created), timeOf(started), time.Duration(took)*time.Millisecond
	if judged != "" {
		was := v.run
		was.Verdict, was.Waiting, was.Started = judged, false, timeOf(judgedAt)
		v.judged = &was
	}
	return v, err
}

// attempts are all stored attempts, an older one before the newer.
func attempts(all []keptRun) []forge.Run {
	out := make([]forge.Run, 0, len(all))
	for i := range all {
		if all[i].judged != nil {
			out = append(out, *all[i].judged)
		}
		out = append(out, all[i].run)
	}
	return out
}

// SaveRuns writes the runs that are new or that tell something new, asked for
// at asked, and says how many those were. They are what makes the file grow, so a full
// one takes only what became of those it has, and refuses the others with
// [sqlitestore.ErrFull].
func (s *Store) SaveRuns(ctx context.Context, site int64, asked time.Time, runs []forge.Run) (changed int64, _ error) {
	var refused error
	for part := range slices.Chunk(runs, runsASave) {
		var n int64
		err := s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
			rows, full := part, s.room(ctx, tx)
			if errors.Is(full, sqlitestore.ErrFull) {
				if rows, err = knownRuns(ctx, tx, site, part); len(rows) < len(part) {
					refused = full
				}
			} else {
				err = full
			}
			if err != nil {
				return err
			}
			n, err = saveRuns(ctx, tx, site, asked, rows)
			return err
		})
		if err != nil {
			return changed, err
		}
		changed += n
	}
	return changed, refused
}

// knownRuns are those of runs that the store has.
func knownRuns(ctx context.Context, tx *sqlitestore.Tx, site int64, runs []forge.Run) (known []forge.Run, err error) {
	for i := range runs {
		var has bool
		if err := tx.QueryRowContext(ctx, `select exists(select 1 from runs where site = ? and repository = ? and id = ?)`, site, runs[i].RepoID, runs[i].ID).Scan(&has); err != nil {
			return nil, err
		}
		if has {
			known = append(known, runs[i])
		}
	}
	return known, nil
}

func saveRuns(ctx context.Context, tx *sqlitestore.Tx, site int64, asked time.Time, runs []forge.Run) (n int64, _ error) {
	for i := range runs {
		wrote, err := saveRun(ctx, tx, site, asked, &runs[i])
		if err != nil {
			return 0, err
		}
		n += wrote
	}
	if n == 0 {
		return 0, nil
	}
	_, err := tx.Changed(ctx, ChangedRuns)
	return n, err
}

// saveRun writes a run. One started again keeps how it went before until the new
// attempt passes or fails.
func saveRun(ctx context.Context, tx *sqlitestore.Tx, site int64, asked time.Time, v *forge.Run) (int64, error) {
	res, err := tx.ExecContext(ctx, `insert into runs(site, repository, id, number, workflow, name, branch, head, url, started_by, verdict, waiting, version, created_at, started_at, took_ms, judged, asked_at)
		values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, nullif(?, 0), '', ?)
		on conflict(site, repository, id) do update set workflow = excluded.workflow, name = excluded.name, branch = excluded.branch, head = excluded.head,
			url = excluded.url, started_by = excluded.started_by, verdict = excluded.verdict, waiting = excluded.waiting, version = excluded.version,
			created_at = excluded.created_at, started_at = excluded.started_at, took_ms = excluded.took_ms, asked_at = excluded.asked_at,
			judged = case when excluded.verdict in ('passing', 'failing') then '' when verdict in ('passing', 'failing') then verdict else judged end,
			judged_at = case when excluded.verdict in ('passing', 'failing') then null when verdict in ('passing', 'failing') then started_at else judged_at end
		where excluded.asked_at >= asked_at and (workflow, name, branch, head, url, started_by, verdict, waiting, created_at, started_at, took_ms) is not
			(excluded.workflow, excluded.name, excluded.branch, excluded.head, excluded.url, excluded.started_by, excluded.verdict, excluded.waiting,
			excluded.created_at, excluded.started_at, excluded.took_ms)`,
		site, v.RepoID, v.ID, v.Number, v.Workflow, v.Name, v.Branch, v.Head, v.URL, v.Trigger, v.Verdict, v.Waiting, v.Version(), millis(v.Created), millis(v.Started), v.Took.Milliseconds(), asked.UnixMilli())
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return n, err
	}
	return n, countRun(ctx, tx, site, v)
}

// DropRun ends a run its site no longer has.
func (s *Store) DropRun(ctx context.Context, site, repository, id int64) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		if err := exec(ctx, tx, `delete from runs where site = ? and repository = ? and id = ?`, site, repository, id); err != nil {
			return err
		}
		_, err := tx.Changed(ctx, ChangedRuns)
		return err
	})
}

// ownStart is [forge.Trigger.Own] of a run r.
const ownStart = `r.started_by not in ('pull_request', 'merge_queue')`

// counting is whether a run r is for a version, or on a branch of its repository p on
// which a failure counts.
const counting = `(r.version = 1 or r.branch = p.default_branch or instr(char(10) || p.branches || char(10), char(10) || r.branch || char(10)) > 0)`

const (
	// judgingLife is how long a run that judges is kept, as long as a failure
	// can last.
	judgingLife = needs.FailureLife + 24*time.Hour
	// runLife is how long another ended run is kept.
	runLife = 10 * 24 * time.Hour
)

// DropOldRuns ends the runs at site that are too old to change anything, and what
// the statistics have counted for long enough.
func (s *Store) DropOldRuns(ctx context.Context, site int64, now time.Time) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		from, err := s.historyFrom(ctx, tx, now)
		return errors.Join(err,
			exec(ctx, tx, `delete from runs as r where r.site = ?1 and (`+beganAt+` < ?2 or `+beganAt+` < ?3 and r.verdict <> 'pending'
				and not (`+ownStart+` and exists(select 1 from repositories p where p.site = r.site and p.number = r.repository and `+counting+`)))`,
				site, now.Add(-judgingLife).UnixMilli(), now.Add(-runLife).UnixMilli()),
			exec(ctx, tx, `delete from counted_runs where started_at < ?`, from),
			exec(ctx, tx, `delete from queue_departures where left_at < ?`, from),
			exec(ctx, tx, `update sites set counted_from = max(counted_from, ?)`, from),
			exec(ctx, tx, `delete from counted_workflows as w where not exists(select 1 from counted_runs h where h.workflow = w.id)`),
			exec(ctx, tx, `delete from counted_repositories as p where not exists(select 1 from counted_runs h where h.site = p.site and h.repository = p.number)
				and not exists(select 1 from repositories r where r.site = p.site and r.number = p.number)`),
			changed(ctx, tx, ChangedHistory),
		)
	})
}

// JudgingRuns are the runs that can judge a branch or a version in a
// repository of connection's owners: the repository's own ones on a branch that
// counts or for a version.
func (s *Store) JudgingRuns(ctx context.Context, connection int64) ([]forge.Run, error) {
	return s.runs(ctx, `select `+runColumns+` from repository_owners o
		join repositories p on p.site = o.site and p.number = o.number and not p.archived and not p.left_out
		join runs r on r.site = o.site and r.repository = o.number
		where o.connection = ? and `+ownStart+` and `+counting, connection)
}

// PendingRuns are the runs that have not ended in a repository of connection's
// owners, one started again with how it went before.
func (s *Store) PendingRuns(ctx context.Context, connection int64) ([]forge.Run, error) {
	return s.runs(ctx, `select `+runColumns+` from repository_owners o
		join repositories p on p.site = o.site and p.number = o.number and not p.archived and not p.left_out
		join runs r on r.site = o.site and r.repository = o.number and r.verdict = 'pending'
		where o.connection = ?`, connection)
}

func (s *Store) runs(ctx context.Context, query string, args ...any) (all []forge.Run, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		stored, failed := sqlitestore.All(ctx, tx, func(r *sql.Rows) (keptRun, error) { return scanRun(r) }, query, args...)
		all = attempts(stored)
		return failed
	})
	return all, err
}

// RunWalks are the times from which each repository's runs are read next.
func (s *Store) RunWalks(ctx context.Context, connection int64) (map[int64]time.Time, error) {
	since := map[int64]time.Time{}
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
			var repository int64
			var at sql.NullInt64
			err := r.Scan(&repository, &at)
			since[repository] = timeOf(at)
			return err
		}, `select repository, since_at from run_walks where connection = ?`, connection)
	})
	return since, err
}

// SaveRunWalk sets from when a repository's runs are read next.
func (s *Store) SaveRunWalk(ctx context.Context, site, connection, repository int64, since time.Time) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, `insert into run_walks(connection, site, repository, since_at) values(?, ?, ?, ?)
			on conflict(connection, repository) do update set since_at = excluded.since_at`, connection, site, repository, since.UnixMilli())
		return err
	})
}
