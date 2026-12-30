package keep

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/go/sqlitestore"
)

// ChangedActions is the kind of a change of the action log.
const ChangedActions = "actions"

// What the action log keeps: whichever ends first.
const (
	actionLife = 90 * 24 * time.Hour
	maxActions = 10_000
)

// Result is how an action ended.
type Result string

// The results. Unknown is one that was sent and whose answer was lost.
const (
	Pending Result = "pending"
	Done    Result = "done"
	Refused Result = "refused"
	Unknown Result = "unknown"
)

// The kinds of a Target that is no item.
const (
	TargetRun      = "run"
	TargetWorkflow = "workflow"
)

// Target is what an action is on: an item by its number, a run or a workflow by
// its id.
type Target struct {
	Repo  forge.Repo
	Kind  string
	Title string
	URL   string
	Site  int64
	ID    int64
}

// Action is one press of a person's, or of a key's.
type Action struct {
	Began, Ended time.Time
	// What is the call, and Detail what it was given.
	What, Detail string
	Who          string
	// Connection is the key of the one that acted.
	Connection string
	Result     Result
	// Reason is why the site refused, in one word.
	Reason string
	// Ticket is the site's own for what it does after its answer, or empty.
	Ticket string
	// ByQueue is a merge through the queue of its branch.
	ByQueue bool
	// Web is the address the site had then.
	Web string
	// Step is the step of a batch it is, or nil.
	Step *StepAt
	Target
	// Number is the action's own.
	Number int64
}

// Actor is the connection that acts on an item, a run or a workflow of a repository:
// one that may push there, before one of which nobody knows, before the others; the
// oldest of those. It is [ErrNoActor] where none sees the item now.
func (s *Store) Actor(ctx context.Context, site, repository int64, item *forge.Address) (Connection, error) {
	where := `join repository_owners o on o.connection = c.id and o.number = ? where c.site = ? order by o.push = 1 desc, o.push = 0 desc, c.id limit 1`
	args := []any{repository, site}
	if item != nil {
		where = `join kept k on k.connection = c.id join items i on i.id = k.item left join repository_owners o on o.connection = c.id and o.number = i.repo_number
			where i.site = ? and i.repo_ref = ? and i.kind = ? and i.number = ? and k.lost_at is null
			order by coalesce(o.push, 0) = 1 desc, coalesce(o.push, 0) = 0 desc, c.id limit 1`
		args = []any{site, item.Repo, item.Kind, item.Number}
	}
	var all []Connection
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
		all, err = connections(ctx, tx, where, args...)
		return err
	})
	if err == nil && len(all) == 0 {
		err = ErrNoActor
	}
	if err != nil {
		return Connection{}, err
	}
	return all[0], nil
}

// UnderWayError says that nobody knows yet how an earlier action on the same ended.
type UnderWayError struct {
	Began  time.Time
	Number int64
}

func (e *UnderWayError) Error() string { return "keep: an earlier action on this has not ended" }

// The calls that look at each other: a merge that waits is taken back.
const (
	whatArm    = "pulls.arm"
	whatCancel = "pulls.cancel_auto_merge"
)

// onSame finds the pending actions on the same thing.
const onSame = `result = 'pending' and site = ? and (ref = ? or repository = ? and repository <> 0) and kind = ? and number = ?`

// lostArm is a merge that was to wait and whose answer was lost. One with a ticket
// is no such: its site merges it already, and nothing takes that back.
const lostArm = `what = '` + whatArm + `' and ticket = ''`

// Begin writes that a is sent now, before it is, and refuses with an
// [UnderWayError] while an earlier one on the same has not ended. One that takes a
// waiting merge back passes that merge.
func (s *Store) Begin(ctx context.Context, a *Action) error {
	var number int64
	err := s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		var earlier, began int64
		switch err := tx.QueryRowContext(ctx, `select id, began_at from actions where `+onSame+` and not (? = '`+whatCancel+`' and `+lostArm+`) limit 1`,
			a.Site, a.Repo.Ref, a.Repo.ForgeID, a.Kind, a.ID, a.What).Scan(&earlier, &began); {
		case err == nil:
			return &UnderWayError{Number: earlier, Began: time.UnixMilli(began).UTC()}
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if err := tx.QueryRowContext(ctx, `insert into actions(site, web, connection, what, repository, ref, path, kind, number, title, url, detail, who, began_at, by_queue, result, reason, ticket)
			values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', '', '') returning id`,
			a.Site, a.Web, a.Connection, a.What, a.Repo.ForgeID, a.Repo.Ref, a.Repo.Path, a.Kind, a.ID, a.Title, a.URL, a.Detail, a.Who, a.Began.UnixMilli(), a.ByQueue).Scan(&number); err != nil {
			return err
		}
		if a.Step != nil {
			if err := errors.Join(
				exec(ctx, tx, `update steps set action = ? where batch = ? and place = ?`, number, a.Step.Batch, a.Step.Place),
				changed(ctx, tx, ChangedJobs),
			); err != nil {
				return err
			}
		}
		return errors.Join(
			exec(ctx, tx, `delete from actions where (began_at < ? or id <= ?) and result <> 'pending' and id not in (select action from steps)`, a.Began.Add(-actionLife).UnixMilli(), number-maxActions),
			changed(ctx, tx, ChangedActions),
		)
	})
	if err == nil {
		a.Number = number
	}
	return err
}

// End writes how a ended, or with a pending result what is known of it until then.
// What has ended stays as it is.
func (s *Store) End(ctx context.Context, a *Action) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		if a.What == whatCancel && a.Result == Done {
			// The merge that waited, if its answer was lost, has ended with this.
			if err := exec(ctx, tx, `update actions set result = 'unknown', reason = 'taken_back', ended_at = ? where `+lostArm+` and `+onSame,
				millis(a.Ended), a.Site, a.Repo.Ref, a.Repo.ForgeID, a.Kind, a.ID); err != nil {
				return err
			}
		}
		return errors.Join(
			exec(ctx, tx, `update actions set ended_at = ?, result = ?, reason = ?, ticket = ? where id = ? and result = 'pending'`, millis(a.Ended), a.Result, a.Reason, a.Ticket, a.Number),
			changed(ctx, tx, ChangedActions),
		)
	})
}

// followed are the actions whose end is looked for at the site, however long that
// takes.
const followed = `('pulls.merge', '` + whatArm + `')`

// Followed are those of them that have not ended, the oldest first.
func (s *Store) Followed(ctx context.Context) ([]Action, error) {
	return read(ctx, s, func(r *sql.Rows) (Action, error) { return scanAction(r) }, `select `+actionColumns+` from actions a where a.result = 'pending' and a.what in `+followed+` order by a.id`)
}

// Interrupted ends what else stands as under way while nothing is: the app stopped,
// or how it ended could not be written. Nobody knows what became of it.
func (s *Store) Interrupted(ctx context.Context) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return exec(ctx, tx, `update actions set result = 'unknown', reason = 'interrupted' where result = 'pending' and what not in `+followed)
	})
}

// Actions is the action log, the newest first.
func (s *Store) Actions(ctx context.Context) ([]Action, error) {
	return read(ctx, s, func(r *sql.Rows) (Action, error) { return scanAction(r) }, `select `+actionColumns+` from actions a order by a.id desc`)
}

const actionColumns = `a.id, a.site, a.web, a.connection, a.what, a.repository, a.ref, a.path, a.kind, a.number, a.title, a.url, a.detail, a.who, a.began_at, a.ended_at, a.result, a.reason, a.ticket, a.by_queue`

func scanAction(r *sql.Rows, more ...any) (a Action, err error) {
	var began int64
	var ended sql.NullInt64
	err = r.Scan(append([]any{&a.Number, &a.Site, &a.Web, &a.Connection, &a.What, &a.Repo.ForgeID, &a.Repo.Ref, &a.Repo.Path, &a.Kind, &a.ID, &a.Title, &a.URL, &a.Detail, &a.Who, &began, &ended, &a.Result, &a.Reason, &a.Ticket, &a.ByQueue}, more...)...)
	a.Began, a.Ended = time.UnixMilli(began).UTC(), timeOf(ended)
	return a, err
}

// Why nothing can be done: nothing is stored under an id, or no connection sees what
// is.
var (
	ErrNoTarget = errors.New("keep: nothing is stored under this id")
	ErrNoActor  = errors.New("keep: no connection sees this now")
)

// ItemAt is an open item by its repository, which is the site's number for it or,
// where that is not known, how the library addresses it.
func (s *Store) ItemAt(ctx context.Context, site int64, repository string, kind forge.Kind, number int64) (it forge.Item, err error) {
	id, byRef := repositoryOf(repository)
	all, err := read(ctx, s, func(r *sql.Rows) (forge.Item, error) {
		h, _, failed := scanHeld(r)
		return h.Item, failed
	}, `select i.id, i.repo_ref, i.repo_number, i.repo, i.kind, i.number, i.title, i.author, i.robot, i.url, i.head, i.target, i.draft,
			i.checks, i.mergeable, i.changes_requested, i.by_queue, i.queued, i.comments, i.created_at, i.updated_at, i.word_read, i.word_by, i.word_at,
			i.asked_at, max(k.owner), max(k.listed), max(k.opened), max(k.assigned), max(k.review), min(k.lost_at), min(k.hidden)
		from items i join kept k on k.item = i.id where i.site = ? and iif(?, i.repo_ref = ?, i.repo_number = ?) and i.kind = ? and i.number = ? group by i.id`,
		site, byRef, repository, id, kind, number)
	return first(all, err)
}

// ClosedAt is the last close of an item from here, its repository as it is called
// today.
func (s *Store) ClosedAt(ctx context.Context, site int64, repository string, kind forge.Kind, number int64) (Action, error) {
	id, byRef := repositoryOf(repository)
	return first(read(ctx, s, func(r *sql.Rows) (Action, error) {
		var ref, path string
		a, err := scanAction(r, &ref, &path)
		a.Repo.Ref, a.Repo.Path = ref, path
		return a, err
	}, `select `+actionColumns+`, coalesce(p.ref, a.ref), coalesce(p.path, a.path) from actions a
			left join repositories p on p.site = a.site and p.number = a.repository
		where a.what like '%.close' and a.result <> 'refused' and a.site = ? and iif(?, a.ref = ?, a.repository = ?) and a.kind = ? and a.number = ? order by a.id desc limit 1`,
		site, byRef, repository, id, kind, number))
}

func repositoryOf(s string) (id int64, byRef bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err != nil
}

func first[T any](all []T, err error) (v T, _ error) {
	if err == nil && len(all) == 0 {
		err = ErrNoTarget
	}
	if err != nil {
		return v, err
	}
	return all[0], nil
}

// FailedRuns are the runs that failed on a commit, of each workflow and what
// started it only where the newest one did.
func (s *Store) FailedRuns(ctx context.Context, site, repository int64, head string) ([]int64, error) {
	return read(ctx, s, func(r *sql.Rows) (id int64, err error) {
		err = r.Scan(&id)
		return id, err
	}, `select r.id from runs r where r.site = ? and r.repository = ? and r.head = ? and r.verdict = 'failing'
		and not exists(select 1 from runs n where n.site = r.site and n.repository = r.repository and n.head = r.head and n.workflow = r.workflow and n.started_by = r.started_by and n.id > r.id)
		order by r.id`, site, repository, head)
}

// RunAt is a stored run with its repository, and WorkflowAt a workflow.
func (s *Store) RunAt(ctx context.Context, site, repository, id int64) (Target, error) {
	return s.target(ctx, `select r.number, r.ref, r.path, n.name, n.url from runs n join repositories r on r.site = n.site and r.number = n.repository
		where n.site = ? and n.repository = ? and n.id = ?`, TargetRun, site, repository, id)
}

// WorkflowAt is a stored workflow with its repository.
func (s *Store) WorkflowAt(ctx context.Context, site, repository, id int64) (Target, error) {
	return s.target(ctx, `select r.number, r.ref, r.path, n.name, n.url from workflows n join repositories r on r.site = n.site and r.number = n.repository
		where n.site = ? and n.repository = ? and n.id = ?`, TargetWorkflow, site, repository, id)
}

func (s *Store) target(ctx context.Context, query, kind string, site, repository, id int64) (Target, error) {
	return first(read(ctx, s, func(r *sql.Rows) (Target, error) {
		t := Target{Site: site, Kind: kind, ID: id}
		err := r.Scan(&t.Repo.ForgeID, &t.Repo.Ref, &t.Repo.Path, &t.Title, &t.URL)
		return t, err
	}, query, site, repository, id))
}
