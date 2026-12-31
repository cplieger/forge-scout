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

// maxActions is how many the action log keeps, whatever their age.
const maxActions = 10_000

// KeepActions sets how long the action log and the batches are kept. Until then none is
// dropped for its age.
func (s *Store) KeepActions(d time.Duration) { s.actions.Store(int64(d)) }

// actionsFrom is from when on they are kept at now, 0 for all of them.
func (s *Store) actionsFrom(ctx context.Context, tx *sqlitestore.Tx, now time.Time) (int64, error) {
	d := time.Duration(s.actions.Load())
	if d == 0 {
		return 0, nil
	}
	return spared(ctx, tx, now.Add(-d))
}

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
	// Person is who alone sees it, 0 for everybody.
	Person int64
}

// Actor is the connection that acts for person on an item, a run or a workflow of a
// repository: an account of theirs at the site, also one that has never seen it where
// none of theirs has, since the site knows best what it may do there. Everybody's account
// acts where theirs may not push, or they have none. It is [ErrNotTheirs] where only
// others have an account, and [ErrNoActor] where nobody sees the item now.
func (s *Store) Actor(ctx context.Context, person, site, repository int64, item *forge.Address) (Connection, error) {
	if _, err := s.Reader(ctx, person, site, repository, item); err != nil {
		return Connection{}, err
	}
	const own, sees = "c.person is @person", "coalesce(k.item, o.number) is not null"
	c, err := s.through(ctx, theirs+` order by case when `+sees+` and coalesce(o.push, 0) <> 2 then iif(`+own+`, 0, 2) when `+sees+` then iif(`+own+`, 3, 4)
		when `+own+` then iif(max(`+own+` and `+sees+`) over (), 5, 1) else 6 end, coalesce(o.push, 0) = 1 desc, c.id limit 1`, person, 0, site, repository, item)
	if errors.Is(err, ErrNoActor) {
		err = ErrNotTheirs
	}
	return c, err
}

// StandIn is everybody's account that knows the repository and may push there, for where
// nobody knows whether by, which acts, may. It is [ErrNoActor] where that is known, where
// there is none, and where the author of the item may do it, as author says, and by is
// theirs.
func (s *Store) StandIn(ctx context.Context, by *Connection, repository int64, item *forge.Address, author bool) (Connection, error) {
	const sees = "coalesce(k.item, o.number) is not null"
	mine := ""
	if author {
		mine = ` and not exists(select 1 from kept k where k.connection = @first and k.item = i.id and k.opened)`
	}
	return s.through(ctx, `c.shared = 1 and `+sees+` and coalesce(o.push, 0) <> 2`+mine+`
		and not exists(select 1 from repository_owners o where o.connection = @first and o.number = ?4 and o.push <> 0) order by coalesce(o.push, 0) = 1 desc, c.id limit 1`,
		Everyone, by.ID, by.Site, repository, item)
}

// Reader is the connection that reads for person what they see, their own before the
// others.
func (s *Store) Reader(ctx context.Context, person, site, repository int64, item *forge.Address) (Connection, error) {
	which := knows // what an owner has whom a connection names, all see
	if item != nil {
		which = "k.item is not null and " + shown
	}
	return s.through(ctx, which+` order by c.person is @person desc, c.shared desc, coalesce(o.push, 0) = 1 desc, c.id limit 1`, person, 0, site, repository, item)
}

// Seer is a connection that sees what by acted on: by itself where it does.
func (s *Store) Seer(ctx context.Context, by *Connection, repository int64, item *forge.Address) (Connection, error) {
	which := knows
	if item != nil {
		which = "k.item is not null"
	}
	return s.through(ctx, which+` order by c.id = @first desc, c.id limit 1`, Everyone, by.ID, by.Site, repository, item)
}

// knows holds where the connection knows the repository, since it names the owner.
const knows = "o.number is not null"

// through is the first of the connections at site that which leaves, or [ErrNoActor]. k
// is what keeps the item for each, and o what each knows of the repository.
func (s *Store) through(ctx context.Context, which string, person, first, site, repository int64, item *forge.Address) (Connection, error) {
	if item == nil {
		item = &forge.Address{}
	}
	var all []Connection
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) (err error) {
		all, err = connections(ctx, tx, `left join items i on i.site = c.site and i.repo_ref = ?1 and i.kind = ?2 and i.number = ?3
				left join kept k on k.connection = c.id and k.item = i.id and k.lost_at is null
				left join repository_owners o on o.connection = c.id and o.number = ?4
			where c.site = ?5 and `+which, item.Repo, item.Kind, item.Number, repository, site, sql.Named("person", person), sql.Named("first", first))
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
	// Person is who alone sees that action, 0 where all do.
	Person int64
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
		if err := underWay(ctx, tx, a, ""); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `insert into actions(site, web, connection, what, repository, ref, path, kind, number, title, url, detail, who, began_at, by_queue, person, result, reason, ticket)
			values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, nullif(?, 0), 'pending', '', '') returning id`,
			a.Site, a.Web, a.Connection, a.What, a.Repo.ForgeID, a.Repo.Ref, a.Repo.Path, a.Kind, a.ID, a.Title, a.URL, a.Detail, a.Who, a.Began.UnixMilli(), a.ByQueue, a.Person).Scan(&number); err != nil {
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
		from, err := s.actionsFrom(ctx, tx, a.Began)
		return errors.Join(err,
			exec(ctx, tx, `delete from actions where (began_at < ? or id <= ?) and result <> 'pending' and id not in (select action from steps)`, from, number-maxActions),
			changed(ctx, tx, ChangedActions),
		)
	})
	if err == nil {
		a.Number = number
	}
	return err
}

// underWay finds an earlier action on the same that has not ended, of those that also holds for.
func underWay(ctx context.Context, tx *sqlitestore.Tx, a *Action, also string) error {
	var began int64
	var earlier UnderWayError
	err := tx.QueryRowContext(ctx, `select id, began_at, ifnull(person, 0) from actions where `+onSame+` and not (? = '`+whatCancel+`' and `+lostArm+`)`+also+` limit 1`,
		a.Site, a.Repo.Ref, a.Repo.ForgeID, a.Kind, a.ID, a.What).Scan(&earlier.Number, &began, &earlier.Person)
	switch {
	case err == nil:
		earlier.Began = time.UnixMilli(began).UTC()
		return &earlier
	case errors.Is(err, sql.ErrNoRows):
		return nil
	}
	return err
}

// UnderWay is the [UnderWayError] with which [Store.Begin] would refuse a after
// [Store.Interrupted], or nil: only a merge goes on beyond its call.
func (s *Store) UnderWay(ctx context.Context, a *Action) error {
	return s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return underWay(ctx, tx, a, ` and what in `+followed)
	})
}

// MayWrite is whether the account of the connection may write in the repository, as its site
// said last.
func (s *Store) MayWrite(ctx context.Context, connection, repository int64) (may forge.Known, _ error) {
	err := s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		return tx.QueryRowContext(ctx, `select coalesce(max(push), 0) from repository_owners where connection = ? and number = ?`, connection, repository).Scan(&may)
	})
	return may, err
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

// Actions is the action log as person sees it, the newest first.
func (s *Store) Actions(ctx context.Context, person int64) ([]Action, error) {
	return read(ctx, s, func(r *sql.Rows) (Action, error) { return scanAction(r) }, `select `+actionColumns+` from actions a where `+open+` order by a.id desc`, sql.Named("person", person))
}

// open holds where the action a is one that the person sees.
const open = `(a.person is null or a.person = @person or @person = ` + everyone + `)`

const actionColumns = `a.id, a.site, a.web, a.connection, a.what, a.repository, a.ref, a.path, a.kind, a.number, a.title, a.url, a.detail, a.who, a.began_at, a.ended_at, a.result, a.reason, a.ticket, a.by_queue, ifnull(a.person, 0)`

func scanAction(r *sql.Rows, more ...any) (a Action, err error) {
	var began int64
	var ended sql.NullInt64
	err = r.Scan(append([]any{&a.Number, &a.Site, &a.Web, &a.Connection, &a.What, &a.Repo.ForgeID, &a.Repo.Ref, &a.Repo.Path, &a.Kind, &a.ID, &a.Title, &a.URL, &a.Detail, &a.Who, &began, &ended, &a.Result, &a.Reason, &a.Ticket, &a.ByQueue, &a.Person}, more...)...)
	a.Began, a.Ended = time.UnixMilli(began).UTC(), timeOf(ended)
	return a, err
}

// Why nothing can be done: nothing is stored under an id, or no connection sees what
// is.
var (
	ErrNoTarget = errors.New("keep: nothing is stored under this id")
	ErrNoActor  = errors.New("keep: no connection sees this now")
	// ErrNotTheirs says that only accounts of others see it.
	ErrNotTheirs = errors.New("keep: no account of the person sees this")
)

// ItemAt is an open item that person sees, by its repository, which is the site's number
// for it or, where that is not known, how the library addresses it. alone says that
// nobody else sees it.
func (s *Store) ItemAt(ctx context.Context, person, site int64, repository string, kind forge.Kind, number int64) (it forge.Item, alone bool, err error) {
	id, byRef := repositoryOf(repository)
	it, err = first(read(ctx, s, func(r *sql.Rows) (forge.Item, error) {
		h, _, failed := scanHeld(r, &alone)
		return h.Item, failed
	}, `select i.id, i.repo_ref, i.repo_number, i.repo, i.kind, i.number, i.title, i.author, i.robot, i.url, i.head, i.target, i.draft,
			i.checks, i.mergeable, i.changes_requested, i.by_queue, i.queued, i.comments, i.created_at, i.updated_at, i.word_read, i.word_by, i.word_at,
			i.asked_at, max(k.owner), max(k.listed), max(k.opened and `+theirs+`), max(k.assigned and `+theirs+`), max(k.review and `+theirs+`), min(k.lost_at), min(k.hidden),
			max(k.listed or c.shared) = 0
		from items i join kept k on k.item = i.id join connections c on c.id = k.connection
		where i.site = @site and iif(@by_ref, i.repo_ref = @ref, i.repo_number = @repository) and i.kind = @kind and i.number = @number and `+shown+` group by i.id`,
		sql.Named("site", site), sql.Named("by_ref", byRef), sql.Named("ref", repository), sql.Named("repository", id), sql.Named("kind", kind), sql.Named("number", number), sql.Named("person", person)))
	return it, alone, err
}

// ClosedAt is the last close of an item from here that person sees, its repository as it
// is called today.
func (s *Store) ClosedAt(ctx context.Context, person, site int64, repository string, kind forge.Kind, number int64) (Action, error) {
	id, byRef := repositoryOf(repository)
	return first(read(ctx, s, func(r *sql.Rows) (Action, error) {
		var ref, path string
		a, err := scanAction(r, &ref, &path)
		a.Repo.Ref, a.Repo.Path = ref, path
		return a, err
	}, `select `+actionColumns+`, coalesce(p.ref, a.ref), coalesce(p.path, a.path) from actions a
			left join repositories p on p.site = a.site and p.number = a.repository
		where a.what like '%.close' and a.result <> 'refused' and a.site = ?1 and iif(?2, a.ref = ?3, a.repository = ?4) and a.kind = ?5 and a.number = ?6 and `+open+` order by a.id desc limit 1`,
		site, byRef, repository, id, kind, number, sql.Named("person", person)))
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
		and not exists(select 1 from runs n where n.site = r.site and n.repository = r.repository and n.head = r.head and n.workflow = r.workflow and n.id > r.id
			and (n.started_by = r.started_by or n.started_by not in ('pull_request', 'merge_queue') and `+ownStart+`))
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
