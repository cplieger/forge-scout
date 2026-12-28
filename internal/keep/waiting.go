package keep

import (
	"context"
	"database/sql"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
)

// ChangedWaiting is the kind of a change of what waits.
const ChangedWaiting = "waiting"

// SiteItems is every open item of a site once, kept for whatever any
// connection to it keeps it for. Labels are left out.
func (s *Store) SiteItems(ctx context.Context, site int64) (all []forge.Item, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (forge.Item, error) {
			h, _, failed := scanHeld(r)
			return h.Item, failed
		}, `select i.id, i.repo_ref, i.repo_number, i.repo, i.kind, i.number, i.title, i.author, i.robot, i.url, i.head, i.target, i.draft,
				i.checks, i.mergeable, i.changes_requested, i.queued, i.comments, i.created_at, i.updated_at, i.word_read, i.word_by, i.word_at,
				i.asked_at, max(k.owner), max(k.listed), max(k.opened), max(k.assigned), max(k.review), min(k.lost_at), min(k.hidden)
			from items i join kept k on k.item = i.id where i.site = ? group by i.id`, site)
		return err
	})
	return all, err
}

// reasonKey is what one stored reason is of: an item, or a line of runs.
type reasonKey struct {
	reason           needs.Reason
	workflow, branch string
	item, repository int64
}

// raised is what of a stored reason can change.
type raised struct {
	mark  string
	since sql.NullInt64
	id    int64
	run   int64
}

// SaveWaiting makes now what waits at site: a reason that is still there
// keeps when it came up, a new one came up at at, or never where first says
// that this is what the app found when it began to look.
func (s *Store) SaveWaiting(ctx context.Context, site int64, at time.Time, first bool, now []needs.Waiting) (changed bool, _ error) {
	up := millis(at)
	up.Valid = !first
	err := s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		was, err := reasons(ctx, tx, site)
		if err != nil {
			return err
		}
		for i := range now {
			wrote, failed := saveWaiting(ctx, tx, site, up, was, &now[i])
			if failed != nil {
				return failed
			}
			changed = changed || wrote
		}
		// What is left of was no longer holds.
		for _, r := range was {
			changed = true
			if _, err = tx.ExecContext(ctx, `delete from waiting where id = ?`, r.id); err != nil {
				return err
			}
		}
		if changed {
			_, err = tx.Changed(ctx, ChangedWaiting)
		}
		return err
	})
	return changed, err
}

func reasons(ctx context.Context, tx *sqlitestore.Tx, site int64) (map[reasonKey]raised, error) {
	was := map[reasonKey]raised{}
	err := sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
		var k reasonKey
		var v raised
		err := r.Scan(&v.id, &k.reason, &k.item, &k.repository, &k.workflow, &k.branch, &v.run, &v.since, &v.mark)
		if err == nil {
			was[k] = v
		}
		return err
	}, `select id, reason, coalesce(item, 0), iif(item is null, repository, 0), workflow, branch, run, since_at, mark from waiting where site = ?`, site)
	return was, err
}

// saveWaiting writes w where it is new or changed, and takes it out of was.
func saveWaiting(ctx context.Context, tx *sqlitestore.Tx, site int64, up sql.NullInt64, was map[reasonKey]raised, w *needs.Waiting) (bool, error) {
	k := reasonKey{reason: w.Reason, repository: w.RepoID, workflow: w.Workflow, branch: w.Branch}
	if w.Item != (forge.Address{}) {
		k.repository = 0
		if err := tx.QueryRowContext(ctx, `select id from items where site = ? and repo_ref = ? and kind = ? and number = ?`,
			site, w.Item.Repo, w.Item.Kind, w.Item.Number).Scan(&k.item); err != nil {
			return false, err
		}
	}
	held, found := was[k]
	delete(was, k)
	since := millis(w.Since)
	if !found {
		_, err := tx.ExecContext(ctx, `insert into waiting(site, reason, band, item, repository, workflow, branch, run, since_at, up_at, mark)
			values(?, ?, ?, nullif(?, 0), ?, ?, ?, ?, ?, ?, ?)`, site, w.Reason, w.Reason.Band(), k.item, w.RepoID, w.Workflow, w.Branch, w.Run, since, up, w.Mark)
		return true, err
	}
	if held == (raised{mark: w.Mark, since: since, id: held.id, run: w.Run}) {
		return false, nil
	}
	_, err := tx.ExecContext(ctx, `update waiting set since_at = ?, mark = ?, run = ? where id = ?`, since, w.Mark, w.Run, held.id)
	return true, err
}

// Waits is what waits at a site, the most pressing first and the oldest before
// the others.
func (s *Store) Waits(ctx context.Context, site int64) (all []Waits, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (v Waits, err error) {
			var since, up sql.NullInt64
			var ref, kind sql.NullString
			var number sql.NullInt64
			err = r.Scan(&v.Reason, &v.RepoID, &v.Workflow, &v.Branch, &v.Run, &since, &up, &v.Mark, &ref, &kind, &number)
			v.Since, v.Up = timeOf(since), timeOf(up)
			v.Item = forge.Address{Repo: ref.String, Kind: forge.Kind(kind.String), Number: int(number.Int64)}
			return v, err
		}, `select w.reason, w.repository, w.workflow, w.branch, w.run, w.since_at, w.up_at, w.mark, i.repo_ref, i.kind, i.number
			from waiting w left join items i on i.id = w.item where w.site = ? order by w.band, w.since_at, w.id limit 100000`, site)
		return err
	})
	return all, err
}

// Waits is one stored reason. Up is when it came up here, zero for what the
// app found when it began to look.
type Waits struct {
	Up time.Time
	needs.Waiting
}
