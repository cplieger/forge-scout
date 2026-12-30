package keep

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
)

// At is the site of a row, and the path of its repository.
type At struct {
	Web, Repo string
	Site      int64
}

// ListedItem is an open item with every reason it waits for, the most pressing first.
type ListedItem struct {
	At
	Lost    time.Time
	Reasons []string
	// Place is where a pull request stands in its queue, nil for none, and LeftQueue
	// when it was put out of it with the commit it has now.
	Place     *forge.Place
	LeftQueue time.Time
	forge.Item
}

// comma parts what a query joined with the character no site allows in a name.
const comma = "\x1f"

func parts(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, comma)
}

// codes parts what a query joined with commas, which no code has.
func codes(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

// OpenItems are the open items of one kind at every site that person sees.
func (s *Store) OpenItems(ctx context.Context, person int64, kind forge.Kind) ([]ListedItem, error) {
	return read(ctx, s, func(r *sql.Rows) (v ListedItem, err error) {
		var labels, reasons string
		var entered, mergesIn, left sql.NullInt64
		var p forge.Place
		h, _, err := scanHeld(r, &v.Site, &v.Web, &labels, &reasons, &p.State, &p.Branch, &p.By, &p.Position, &entered, &mergesIn, &left)
		if err != nil {
			return v, err
		}
		if entered.Valid {
			p.Number, p.Entered, p.MergesIn = h.Item.Number, timeOf(entered), time.Duration(mergesIn.Int64)*time.Millisecond
			v.Place = &p
		}
		v.LeftQueue = timeOf(left)
		v.Item, v.Lost, v.At.Repo, v.Reasons = h.Item, h.Lost, h.Item.Repo, codes(reasons)
		slices.SortFunc(v.Reasons, func(a, b string) int {
			return cmp.Compare(slices.Index(needs.Reasons, needs.Reason(a)), slices.Index(needs.Reasons, needs.Reason(b)))
		})
		v.Labels = parts(labels)
		return v, nil
	}, `select i.id, i.repo_ref, i.repo_number, i.repo, i.kind, i.number, i.title, i.author, i.robot, i.url, i.head, i.target, i.draft,
			i.checks, i.mergeable, i.changes_requested, i.by_queue, i.queued, i.comments, i.created_at, i.updated_at, i.word_read, i.word_by, i.word_at,
			i.asked_at, max(k.owner), max(k.listed), max(k.opened and `+theirs+`), max(k.assigned and `+theirs+`), max(k.review and `+theirs+`), iif(count(k.lost_at) = count(*), min(k.lost_at), null), min(k.hidden),
			i.site, s.web,
			coalesce((select group_concat(name, char(31)) from (select name from item_labels where item = i.id order by name)), ''),
			coalesce((select group_concat(distinct w.reason) from waiting w where w.item = i.id and `+concerns+`), ''),
			coalesce(q.state, ''), coalesce(q.branch, ''), coalesce(q.entered_by, ''), coalesce(q.position, 0), q.entered_at, q.merges_in,
			(select max(left_at) from queue_departures where site = i.site and repository = i.repo_number and number = i.number and merged = 0 and head = i.head and q.site is null)
		from items i join sites s on s.id = i.site join kept k on k.item = i.id join connections c on c.id = k.connection
			left join queue_places q on q.site = i.site and q.repository = i.repo_number and q.number = i.number and i.kind = 'pull_request'
		where i.kind = @kind and `+shown+` group by i.id`, sql.Named("kind", kind), sql.Named("person", person))
}

// ListedRun is a run.
type ListedRun struct {
	At
	forge.Run
	// Repaired is one that failed and passed when it ran again.
	Repaired bool
}

// Runs are the stored runs of every site, each as its newest attempt.
func (s *Store) Runs(ctx context.Context) ([]ListedRun, error) {
	return read(ctx, s, func(r *sql.Rows) (v ListedRun, err error) {
		kept, err := scanRun(r, &v.Site, &v.Web, &v.Repo, &v.Repaired)
		v.Run = kept.run
		return v, err
	}, `select `+runColumns+`, r.site, s.web, p.path, coalesce(c.repaired, 0) from runs r join sites s on s.id = r.site join repositories p on p.site = r.site and p.number = r.repository
		left join counted_runs c on c.site = r.site and c.repository = r.repository and c.id = r.id`)
}

// ListedWorkflow is a workflow with its newest run on the default branch.
type ListedWorkflow struct {
	// Failing is from when on its newest judged run there fails, zero while it
	// does not.
	Failing time.Time
	// LastAt is zero for a workflow without a run.
	LastAt  time.Time
	LastURL string
	Last    forge.Verdict
	// Failures is how many of its runs there have failed since then.
	Failures int
	At
	forge.Workflow
}

// What a workflow w of a repository p has on its default branch: a run n of its own, and a
// reason a that it fails.
const (
	onDefault  = `n.site = w.site and n.repository = w.repository and n.workflow = w.path and n.branch = p.default_branch and n.started_by not in ('pull_request', 'merge_queue')`
	failsThere = `a.site = w.site and a.item is null and a.repository = w.repository and a.workflow = w.path and a.branch = p.default_branch and a.head = '' and a.finding = '' and a.reason = 'workflow_failing'`
)

// AllWorkflows are the workflows of every site.
func (s *Store) AllWorkflows(ctx context.Context) ([]ListedWorkflow, error) {
	return read(ctx, s, func(r *sql.Rows) (v ListedWorkflow, err error) {
		var failing, last sql.NullInt64
		v.Workflow, err = scanWorkflow(r, &v.Site, &v.Web, &v.Repo, &failing, &last, &v.LastURL, &v.Last, &v.Failures)
		v.Failing, v.LastAt = timeOf(failing), timeOf(last)
		return v, err
	}, `select w.repository, w.id, w.path, w.name, w.url, w.state, o.since_at, w.site, s.web, p.path,
			(select coalesce(a.since_at, 0) from waiting a where `+failsThere+`),
			coalesce(r.started_at, r.created_at), coalesce(r.url, ''), coalesce(r.verdict, ''),
			(select count(*) from runs n join waiting a on `+failsThere+` where `+onDefault+` and n.verdict = 'failing' and coalesce(n.started_at, n.created_at, 0) >= coalesce(a.since_at, 0))
		from workflows w join sites s on s.id = w.site join repositories p on p.site = w.site and p.number = w.repository
			left join workflow_off_since o on o.site = w.site and o.repository = w.repository and o.workflow = w.id
			left join runs r on r.site = w.site and r.repository = w.repository and r.id = (select n.id from runs n
				where `+onDefault+`
				order by n.started_at desc, n.id desc limit 1)
		where not p.archived and not p.left_out`)
}

// ListedFinding is an open security finding.
type ListedFinding struct {
	At
	forge.Finding
}

// AllFindings are the open findings of every site.
func (s *Store) AllFindings(ctx context.Context) ([]ListedFinding, error) {
	return read(ctx, s, func(r *sql.Rows) (v ListedFinding, err error) {
		v.Finding, err = scanFinding(r, &v.Site, &v.Web, &v.Repo)
		return v, err
	}, `select `+findingColumns+`, f.site, s.web, p.path from findings f join sites s on s.id = f.site
		join repositories p on p.site = f.site and p.number = f.repository and not p.archived and not p.left_out`)
}

// ListedRepository is a repository with how much is open there.
type ListedRepository struct {
	Web string
	forge.Repo
	Site                    int64
	Pulls, Issues, Findings int
}

// AllRepositories are the repositories of every site.
func (s *Store) AllRepositories(ctx context.Context) ([]ListedRepository, error) {
	return read(ctx, s, func(r *sql.Rows) (v ListedRepository, err error) {
		v.Repo, err = scanRepository(r, &v.Site, &v.Web, &v.Pulls, &v.Issues, &v.Findings)
		return v, err
	}, `select r.number, r.ref, r.path, r.default_branch, r.branches, r.methods, r.url, r.archived, r.left_out, r.fork, r.private, max(o.owner), coalesce(min(nullif(o.push, 0)), 0), r.site, s.web,
			(select count(*) from items i where i.site = r.site and i.repo_number = r.number and i.kind = 'pull_request'),
			(select count(*) from items i where i.site = r.site and i.repo_number = r.number and i.kind = 'issue'),
			(select count(*) from findings f where f.site = r.site and f.repository = r.number)
		from repositories r join sites s on s.id = r.site join repository_owners o on o.site = r.site and o.number = r.number group by r.site, r.number`)
}

// read is all rows of one query.
func read[T any](ctx context.Context, s *Store, scan func(*sql.Rows) (T, error), query string, args ...any) (all []T, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, err = sqlitestore.All(ctx, tx, scan, query, args...)
		return err
	})
	return all, err
}
