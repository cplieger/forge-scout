package keep

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
)

// ChangedWaiting is the kind of a change of what waits.
const ChangedWaiting = "waiting"

// Stand is what is stored of a site, whichever connection read it.
type Stand struct {
	// Listed says when each repository's workflows were last listed, and
	// Workflows are those.
	Listed    map[int64]time.Time
	Workflows []forge.Workflow
	// Repositories are each owner's, a repository of two connections once: the
	// token can push to it where one of theirs can.
	Repositories []forge.Repo
	// Items are the open ones, each kept for whatever is everybody's business: its owner
	// is named, or an account that is everybody's opened it, is assigned or is asked.
	// Labels are left out.
	Items []forge.Item
	// Theirs is what the accounts of one person each have to do with an item.
	Theirs []Theirs
	// Runs are those that can judge a branch or a version, those that have not
	// ended, and whatever ran on the same workflow and branch as one of these: a
	// newer run overtakes it.
	Runs []forge.Run
	// Findings are the open ones.
	Findings []forge.Finding
}

// Theirs is why an item is the business of a person.
type Theirs struct {
	forge.Address
	Person int64
	Why    forge.Why
}

func stand(ctx context.Context, tx *sqlitestore.Tx, site int64) (v Stand, err error) {
	v.Repositories, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (forge.Repo, error) { return scanRepository(r) }, `select r.number, r.ref, r.path, r.default_branch, r.branches, r.methods, r.url, r.archived, r.left_out, r.fork, r.private,
			max(o.owner), coalesce(min(nullif(o.push, 0)), 0)
		from repositories r join repository_owners o on o.site = r.site and o.number = r.number where r.site = ? group by r.number`, site)
	if err != nil {
		return v, err
	}
	v.Items, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (forge.Item, error) {
		h, _, failed := scanHeld(r)
		return h.Item, failed
	}, `select i.id, i.repo_ref, i.repo_number, i.repo, i.kind, i.number, i.title, i.author, i.robot, i.url, i.head, i.target, i.draft,
			i.checks, i.mergeable, i.changes_requested, i.by_queue, i.queued, i.comments, i.created_at, i.updated_at, i.word_read, i.word_by, i.word_at,
			i.asked_at, max(k.owner), max(k.listed), max(k.opened * c.shared), max(k.assigned * c.shared), max(k.review * c.shared), min(k.lost_at), min(k.hidden)
		from items i join kept k on k.item = i.id join connections c on c.id = k.connection where i.site = ? group by i.id`, site)
	if err != nil {
		return v, err
	}
	v.Theirs, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (t Theirs, err error) {
		err = r.Scan(&t.Repo, &t.Kind, &t.Number, &t.Person, &t.Why.Opened, &t.Why.Assigned, &t.Why.Review)
		return t, err
	}, `select i.repo_ref, i.kind, i.number, c.person, max(k.opened), max(k.assigned), max(k.review) from items i join kept k on k.item = i.id join connections c on c.id = k.connection
		where i.site = ? and c.person is not null and k.opened + k.assigned + k.review > 0 group by i.id, c.person order by c.person, i.id`, site)
	if err != nil {
		return v, err
	}
	runs, err := sqlitestore.All(ctx, tx, func(r *sql.Rows) (keptRun, error) { return scanRun(r) }, `select `+runColumns+` from repositories p join runs r on r.site = p.site and r.repository = p.number
		where p.site = ? and not p.archived and not p.left_out and exists(select 1 from repository_owners o where o.site = p.site and o.number = p.number)
			and (r.started_by = 'other' and `+counting+`
				or exists(select 1 from runs w where w.site = r.site and w.repository = r.repository and w.workflow = r.workflow and w.branch = r.branch and w.verdict = 'pending'))`, site)
	if err != nil {
		return v, err
	}
	v.Runs = attempts(runs)
	if v.Workflows, v.Listed, err = workflowsOf(ctx, tx, site); err != nil {
		return v, err
	}
	v.Findings, err = sqlitestore.All(ctx, tx, func(r *sql.Rows) (forge.Finding, error) { return scanFinding(r) }, `select `+findingColumns+` from findings f join repositories p on p.site = f.site and p.number = f.repository and not p.archived and not p.left_out where f.site = ?`, site)
	return v, err
}

// reasonKey is what one stored reason is of: an item, a line of runs, or a
// finding.
type reasonKey struct {
	reason                   needs.Reason
	workflow, branch, commit string
	finding                  string
	item, repository, person int64
}

// raised is what of a stored reason can change.
type raised struct {
	mark      string
	since, up sql.NullInt64
	id        int64
	run       int64
}

// Judge stores what judge says waits at site: a reason that is still there
// keeps when it came up, and a new one came up at at, or never where it was
// there before the app looked: found with its first reading, or a failure that
// began before that, or before a person named its branch, and was found later. All of it is one save, so that no reading comes
// between what is judged and what is stored.
func (s *Store) Judge(ctx context.Context, site int64, at time.Time, judge func(*Stand) []needs.Waiting) (waits int, changed bool, _ error) {
	err := s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, err := stand(ctx, tx, site)
		if err != nil {
			return err
		}
		now := judge(&all)
		waits = len(now)
		if changed, err = replace(ctx, tx, site, at, now); err != nil {
			return err
		}
		if changed {
			if _, err = tx.Changed(ctx, ChangedWaiting); err != nil {
				return err
			}
		}
		return errors.Join(settleMutes(ctx, tx, site, at), told(ctx, tx, site))
	})
	return waits, changed, err
}

// replace makes now what waits at site.
func replace(ctx context.Context, tx *sqlitestore.Tx, site int64, at time.Time, now []needs.Waiting) (changed bool, _ error) {
	was, err := reasons(ctx, tx, site)
	if err != nil {
		return false, err
	}
	one := map[reasonKey]raised{} // the reasons of one person each, as everybody's
	for k, v := range was {
		if k.person != 0 {
			k.person = 0
			one[k] = v
		}
	}
	for i := range now {
		wrote, failed := saveWaiting(ctx, tx, site, at, was, one, &now[i])
		if failed != nil {
			return false, failed
		}
		changed = changed || wrote
	}
	// What is left of was no longer holds.
	for _, r := range was {
		if _, err := tx.ExecContext(ctx, `delete from waiting where id = ?`, r.id); err != nil {
			return false, err
		}
	}
	return changed || len(was) > 0, nil
}

// told ends the quiet of what was judged once, a repository's, which only what
// has no date asks for, when its runs were read whole. A site works out whether a pull request can be merged only
// when somebody asks, so until it has, that it is ready is no news (2).
func told(ctx context.Context, tx *sqlitestore.Tx, site int64) error {
	if _, err := tx.ExecContext(ctx, `update kept set quiet = (select iif(kind = 'pull_request' and mergeable = 0, 2, 0) from items where id = kept.item)
		where quiet > 0 and connection in (select id from connections where site = ?)`, site); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `update findings set quiet = 0 where site = ? and quiet = 1`, site); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `update repository_owners set quiet = 0 where quiet = 1 and site = ?
		and exists(select 1 from run_walks w where w.connection = repository_owners.connection and w.repository = repository_owners.number)`, site)
	return err
}

func reasons(ctx context.Context, tx *sqlitestore.Tx, site int64) (map[reasonKey]raised, error) {
	was := map[reasonKey]raised{}
	err := sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
		var k reasonKey
		var v raised
		err := r.Scan(&v.id, &k.reason, &k.item, &k.repository, &k.workflow, &k.branch, &k.commit, &k.finding, &v.run, &v.since, &v.mark, &k.person, &v.up)
		if err == nil {
			was[k] = v
		}
		return err
	}, `select id, reason, coalesce(item, 0), iif(item is null, repository, 0), workflow, branch, head, finding, run, since_at, mark, ifnull(person, 0), up_at from waiting where site = ?`, site)
	return was, err
}

// saveWaiting writes w where it is new or changed, and takes it out of was. One that
// moves from a person to everybody, or back, since an owner is named by now or an account
// is another's, is no newer than it was.
func saveWaiting(ctx context.Context, tx *sqlitestore.Tx, site int64, at time.Time, was, one map[reasonKey]raised, w *needs.Waiting) (bool, error) {
	k := reasonKey{reason: w.Reason, repository: w.RepoID, workflow: w.Workflow, branch: w.Branch, commit: w.Commit, finding: w.Finding, person: w.Person}
	if w.Item != (forge.Address{}) {
		k.repository = 0
		if err := tx.QueryRowContext(ctx, `select id from items where site = ? and repo_ref = ? and kind = ? and number = ?`,
			site, w.Item.Repo, w.Item.Kind, w.Item.Number).Scan(&k.item); err != nil {
			return false, err
		}
	}
	held, found := was[k]
	delete(was, k)
	since, up := millis(w.Since), millis(at)
	moved, from := one[k], k
	if from.person = 0; w.Person != 0 {
		moved = was[from]
	}
	if moved.id != 0 {
		up = moved.up
	}
	if !found {
		_, err := tx.ExecContext(ctx, `insert into waiting(site, reason, band, item, repository, workflow, branch, run, since_at, up_at, mark, head, finding, person)
			values(?1, ?2, ?3, nullif(?4, 0), ?5, ?6, ?7, ?8, ?9,
				iif(?15, ?10, iif(exists(select 1 from kept where item = ?4 and (quiet = 1 or quiet = 2 and ?2 = 'pr_ready'))
					or ?13 <> '' and exists(select 1 from findings where site = ?1 and repository = ?5 and kind || ' ' || id = ?13 and quiet = 1)
					or ?4 = 0 and ?13 = '' and iif(?9 is null, ?2 = 'workflow_disabled_inactivity' or exists(select 1 from repository_owners where site = ?1 and number = ?5 and quiet = 1),
						?9 <= max(coalesce((select min(r.first_whole_at) from repository_owners o join reads r on r.connection = o.connection and r.list = 'repositories ' || o.owner
							where o.site = ?1 and o.number = ?5), ?9), coalesce((select branches_at from repositories where site = ?1 and number = ?5), 0))),
					null, ?10)), ?11, ?12, ?13, nullif(?14, 0))`,
			site, w.Reason, w.Reason.Band(), k.item, w.RepoID, w.Workflow, w.Branch, w.Run, since, up, w.Mark, w.Commit, w.Finding, w.Person, moved.id != 0)
		return true, err
	}
	if held == (raised{mark: w.Mark, since: since, up: held.up, id: held.id, run: w.Run}) {
		return false, nil
	}
	_, err := tx.ExecContext(ctx, `update waiting set since_at = ?, mark = ?, run = ? where id = ?`, since, w.Mark, w.Run, held.id)
	return true, err
}

// Waits is one stored reason. Up is when it came up here, zero for what was
// there before the app looked.
type Waits struct {
	Up time.Time
	// MutedAt is when MutedBy muted it, zero while it is not muted.
	MutedAt time.Time
	MutedBy string
	needs.Waiting
	ID int64
}
