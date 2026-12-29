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
	// Web is the address the site had then.
	Web string
	Target
	// Number is the action's own.
	Number int64
}

// Actors are the connections that can act on an item, a run or a workflow of a
// repository, the best first: one that may push there, then the oldest.
func (s *Store) Actors(ctx context.Context, site, repository int64, item *forge.Address) (all []Connection, err error) {
	where := `join repository_owners o on o.connection = c.id and o.number = ? where c.site = ? order by o.push desc, c.id`
	args := []any{repository, site}
	if item != nil {
		where = `join kept k on k.connection = c.id join items i on i.id = k.item left join repository_owners o on o.connection = c.id and o.number = i.repo_number
			where i.site = ? and i.repo_ref = ? and i.kind = ? and i.number = ? and k.lost_at is null order by coalesce(o.push, 0) desc, c.id`
		args = []any{site, item.Repo, item.Kind, item.Number}
	}
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, err = connections(ctx, tx, where, args...)
		return err
	})
	return all, err
}

// Begin writes that a is sent now, before it is.
func (s *Store) Begin(ctx context.Context, a *Action) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		if err := tx.QueryRowContext(ctx, `insert into actions(site, web, connection, what, repository, ref, path, kind, number, title, url, detail, who, began_at, result, reason)
			values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', '') returning id`,
			a.Site, a.Web, a.Connection, a.What, a.Repo.ForgeID, a.Repo.Ref, a.Repo.Path, a.Kind, a.ID, a.Title, a.URL, a.Detail, a.Who, a.Began.UnixMilli()).Scan(&a.Number); err != nil {
			return err
		}
		return errors.Join(
			exec(ctx, tx, `delete from actions where began_at < ? or id <= ?`, a.Began.Add(-actionLife).UnixMilli(), a.Number-maxActions),
			changed(ctx, tx, ChangedActions),
		)
	})
}

// End writes how a ended.
func (s *Store) End(ctx context.Context, a *Action) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return errors.Join(
			exec(ctx, tx, `update actions set ended_at = ?, result = ?, reason = ? where id = ?`, a.Ended.UnixMilli(), a.Result, a.Reason, a.Number),
			changed(ctx, tx, ChangedActions),
		)
	})
}

// Interrupted ends what stands as under way while nothing is: the app stopped, or
// how it ended could not be written. Nobody knows what became of it.
func (s *Store) Interrupted(ctx context.Context) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return exec(ctx, tx, `update actions set result = 'unknown', reason = 'interrupted' where result = 'pending'`)
	})
}

// Actions is the action log, the newest first.
func (s *Store) Actions(ctx context.Context) ([]Action, error) {
	return read(ctx, s, scanAction, `select `+actionColumns+` from actions a order by a.id desc`)
}

const actionColumns = `a.id, a.site, a.web, a.connection, a.what, a.repository, a.ref, a.path, a.kind, a.number, a.title, a.url, a.detail, a.who, a.began_at, a.ended_at, a.result, a.reason`

func scanAction(r *sql.Rows) (a Action, err error) {
	var began int64
	var ended sql.NullInt64
	err = r.Scan(&a.Number, &a.Site, &a.Web, &a.Connection, &a.What, &a.Repo.ForgeID, &a.Repo.Ref, &a.Repo.Path, &a.Kind, &a.ID, &a.Title, &a.URL, &a.Detail, &a.Who, &began, &ended, &a.Result, &a.Reason)
	a.Began, a.Ended = time.UnixMilli(began).UTC(), timeOf(ended)
	return a, err
}

// ErrNoTarget says that nothing is stored under an id.
var ErrNoTarget = errors.New("keep: nothing is stored under this id")

// ItemAt is an open item by its repository, which is the site's number for it or,
// where that is not known, how the library addresses it.
func (s *Store) ItemAt(ctx context.Context, site int64, repository string, kind forge.Kind, number int64) (it forge.Item, err error) {
	id, byRef := repositoryOf(repository)
	all, err := read(ctx, s, func(r *sql.Rows) (forge.Item, error) {
		h, _, failed := scanHeld(r)
		return h.Item, failed
	}, `select i.id, i.repo_ref, i.repo_number, i.repo, i.kind, i.number, i.title, i.author, i.robot, i.url, i.head, i.target, i.draft,
			i.checks, i.mergeable, i.changes_requested, i.queued, i.comments, i.created_at, i.updated_at, i.word_read, i.word_by, i.word_at,
			i.asked_at, max(k.owner), max(k.listed), max(k.opened), max(k.assigned), max(k.review), min(k.lost_at), min(k.hidden)
		from items i join kept k on k.item = i.id where i.site = ? and iif(?, i.repo_ref = ?, i.repo_number = ?) and i.kind = ? and i.number = ? group by i.id`,
		site, byRef, repository, id, kind, number)
	return first(all, err)
}

// ClosedAt is the last close of an item from here.
func (s *Store) ClosedAt(ctx context.Context, site int64, repository string, kind forge.Kind, number int64) (Action, error) {
	id, byRef := repositoryOf(repository)
	return first(read(ctx, s, scanAction, `select `+actionColumns+` from actions a
		where a.what like '%.close' and a.result <> 'refused' and a.site = ? and iif(?, a.ref = ?, a.repository = ?) and a.kind = ? and a.number = ? order by a.id desc limit 1`, site, byRef, repository, id, kind, number))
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
