package keep

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/needsapi"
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
			and (`+ownStart+` and `+counting+`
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

// of is the same reason for another person.
func (k reasonKey) of(person int64) reasonKey { //nolint:gocritic // a changed copy is what it is for
	k.person = person
	return k
}

// raised is what of a stored reason can change, and what it is of.
type raised struct {
	mark      string
	thing     string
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
		return told(ctx, tx, site)
	})
	return waits, changed, err
}

// saving is one save of what waits at a site.
type saving struct {
	tx *sqlitestore.Tx
	at time.Time
	// was are the reasons that no longer hold so far, and one those of one person each as
	// everybody's.
	was, one map[reasonKey]raised
	// muted are the marks of what is muted, by reason and thing.
	muted map[[2]string]string
	over  over
	site  int64
}

// replace makes now what waits at site.
func replace(ctx context.Context, tx *sqlitestore.Tx, site int64, at time.Time, now []needs.Waiting) (changed bool, _ error) {
	was, err := reasons(ctx, tx, site)
	if err != nil {
		return false, err
	}
	muted, err := needsapi.MutedEntries(ctx, tx)
	if err != nil {
		return false, err
	}
	s := &saving{tx: tx, at: at, was: was, one: map[reasonKey]raised{}, muted: map[[2]string]string{}, over: over{}, site: site}
	for k, v := range was {
		if k.person != 0 {
			s.one[k.of(0)] = v
		}
	}
	for i := range muted {
		s.muted[[2]string{muted[i].Code, thingOf(&muted[i])}] = muted[i].Mark
	}
	holds := map[reasonKey]bool{}
	for i := range now {
		k, wrote, failed := s.save(ctx, &now[i])
		if failed != nil {
			return false, failed
		}
		changed = changed || wrote
		holds[k], holds[k.of(Everyone)] = true, true
	}
	return changed || len(was) > 0, s.end(ctx, holds)
}

// end takes away what is left of was, which no longer holds, and ends the mutes that end
// with it.
func (s *saving) end(ctx context.Context, holds map[reasonKey]bool) error {
	for k, r := range s.was {
		if err := exec(ctx, s.tx, `delete from waiting where id = ?`, r.id); err != nil {
			return err
		}
		switch {
		case k.reason == needs.WorkflowFailing || k.reason == needs.ReleaseFailing:
			// Seen to have passed, the next failure is another one, also when no run from before is left.
			passed, err := s.passed(ctx, k, r.run)
			if err != nil {
				return err
			}
			if passed {
				s.over.add(r.thing, k.reason)
			}
		case !slices.Contains(oneTime, k.reason):
		case !holds[k.of(Everyone)]:
			s.over.add(r.thing, k.reason)
		case k.person != 0 && !holds[k.of(0)]: // it did not move, and somebody else has it still
			s.over.add(r.thing+"@"+PersonOf(k.person), k.reason)
		}
	}
	return s.over.forget(ctx, s.tx)
}

// passed reports a run of the line k that passed after this one failed.
func (s *saving) passed(ctx context.Context, k reasonKey, failed int64) (is bool, _ error) { //nolint:gocritic // a key
	err := s.tx.QueryRowContext(ctx, `select exists(select 1 from runs r where r.site = ?1 and r.repository = ?2 and r.workflow = ?3 and r.branch = ?4 and r.verdict = 'passing' and `+ownStart+`
			and r.started_at >= coalesce((select started_at from runs where site = ?1 and repository = ?2 and id = ?5), 0))`, s.site, k.repository, k.workflow, k.branch, failed).Scan(&is)
	return is, err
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
		w := Waits{Site: site}
		err := r.Scan(append(w.thing(), &v.id, &k.reason, &k.item, &k.repository, &v.run, &v.since, &v.mark, &k.person, &v.up)...)
		if err == nil {
			k.workflow, k.branch, k.commit, k.finding, v.thing = w.Workflow, w.Branch, w.Commit, w.Finding, w.Thing()
			was[k] = v
		}
		return err
	}, `select `+thingColumns+`, w.id, w.reason, coalesce(w.item, 0), iif(w.item is null, w.repository, 0), w.run, w.since_at, w.mark, ifnull(w.person, 0), w.up_at
		from waiting w left join items i on i.id = w.item where w.site = ?`, site)
	return was, err
}

// save writes w where it is new or changed, and takes it out of was. One that
// moves from a person to everybody, or back, since an owner is named by now or an account
// is another's, is no newer than it was.
func (s *saving) save(ctx context.Context, w *needs.Waiting) (k reasonKey, wrote bool, _ error) {
	k = reasonKey{reason: w.Reason, repository: w.RepoID, workflow: w.Workflow, branch: w.Branch, commit: w.Commit, finding: w.Finding, person: w.Person}
	if w.Item != (forge.Address{}) {
		k.repository = 0
		if err := s.tx.QueryRowContext(ctx, `select id from items where site = ? and repo_ref = ? and kind = ? and number = ?`,
			s.site, w.Item.Repo, w.Item.Kind, w.Item.Number).Scan(&k.item); err != nil {
			return k, false, err
		}
	}
	held, found := s.was[k]
	delete(s.was, k)
	since, up, of := millis(w.Since), millis(s.at), &Waits{Site: s.site, Waiting: *w}
	if w.Oldest { // the same failure as before, whose first runs are no longer stored
		if mark := s.muted[[2]string{string(w.Reason), of.Thing()}]; found {
			since, of.Mark = held.since, held.mark
		} else if mark != "" {
			of.Mark = mark
		}
	}
	moved := s.one[k]
	if w.Person != 0 {
		moved = s.was[k.of(0)]
	}
	if moved.id != 0 {
		up = moved.up
	}
	if !found || held.mark != of.Mark {
		s.over.raise(of)
	}
	if !found {
		_, err := s.tx.ExecContext(ctx, `insert into waiting(site, reason, item, repository, workflow, branch, run, since_at, up_at, mark, head, finding, person)
			values(?1, ?2, nullif(?3, 0), ?4, ?5, ?6, ?7, ?8,
				iif(?14, ?9, iif(exists(select 1 from kept where item = ?3 and (quiet = 1 or quiet = 2 and ?2 = 'pr_ready'))
					or ?12 <> '' and exists(select 1 from findings where site = ?1 and repository = ?4 and kind || ' ' || id = ?12 and quiet = 1)
					or ?3 = 0 and ?12 = '' and iif(?8 is null, ?2 = 'workflow_disabled_inactivity' or exists(select 1 from repository_owners where site = ?1 and number = ?4 and quiet = 1),
						?8 <= max(coalesce((select min(r.first_whole_at) from repository_owners o join reads r on r.connection = o.connection and r.list = 'repositories ' || o.owner
							where o.site = ?1 and o.number = ?4), ?8), coalesce((select chosen_at from repositories where site = ?1 and number = ?4), 0))),
					null, ?9)), ?10, ?11, ?12, nullif(?13, 0))`,
			s.site, w.Reason, k.item, w.RepoID, w.Workflow, w.Branch, w.Run, since, up, of.Mark, w.Commit, w.Finding, w.Person, moved.id != 0)
		return k, true, err
	}
	if held == (raised{mark: of.Mark, since: since, up: held.up, id: held.id, run: w.Run, thing: held.thing}) {
		return k, false, nil
	}
	_, err := s.tx.ExecContext(ctx, `update waiting set since_at = ?, mark = ?, run = ? where id = ?`, since, of.Mark, w.Run, held.id)
	return k, true, err
}
