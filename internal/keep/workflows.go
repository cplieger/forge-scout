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

// ChangedWorkflows is the kind of a change of the workflows.
const ChangedWorkflows = "workflows"

const workflowColumns = `w.repository, w.id, w.path, w.name, w.url, w.state, o.since_at
	from workflows w left join workflow_off_since o on o.site = w.site and o.repository = w.repository and o.workflow = w.id`

func scanWorkflow(r *sql.Rows, more ...any) (v forge.Workflow, err error) {
	var off sql.NullInt64
	err = r.Scan(append([]any{&v.RepoID, &v.ID, &v.Path, &v.Name, &v.URL, &v.State, &off}, more...)...)
	v.OffSince = timeOf(off)
	return v, err
}

// SaveWorkflows writes a repository's workflows as they were at asked, from a
// list read whole: those it lacks are gone.
func (s *Store) SaveWorkflows(ctx context.Context, site, repository int64, asked time.Time, read []forge.Workflow) error {
	return s.db.Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		var before bool
		if err := tx.QueryRowContext(ctx, `select exists(select 1 from repositories where site = ? and number = ? and workflows_at is not null)`, site, repository).Scan(&before); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `update repositories set workflows_at = ?1 where site = ?2 and number = ?3 and coalesce(workflows_at, 0) <= ?1`, asked.UnixMilli(), site, repository)
		if err != nil {
			return err
		}
		// A newer list is stored, or the repository is gone.
		if n, failed := res.RowsAffected(); failed != nil || n == 0 {
			return failed
		}
		known, err := sqlitestore.All(ctx, tx, func(r *sql.Rows) (forge.Workflow, error) { return scanWorkflow(r) }, `select `+workflowColumns+` where w.site = ? and w.repository = ?`, site, repository)
		if err != nil || sameWorkflows(known, read) {
			return err
		}
		return errors.Join(
			// Nobody knows since when those are off that were so in the first list.
			replaceWorkflows(ctx, tx, site, repository, sql.NullInt64{Int64: asked.UnixMilli(), Valid: before}, read),
			onAgain(site, repository, known, read).forget(ctx, tx),
			changed(ctx, tx, ChangedWorkflows),
		)
	})
}

// onAgain are the workflows that were off and run again by now: it is news when they go off
// once more.
func onAgain(site, repository int64, known, read []forge.Workflow) over {
	on := over{}
	for i := range known {
		if k := &known[i]; k.State == forge.WorkflowOffInactivity && slices.ContainsFunc(read, func(w forge.Workflow) bool { return w.ID == k.ID && w.State != k.State }) {
			on.add((&Waits{Site: site, RepoID: repository, Workflow: k.Path}).Thing(), needs.WorkflowDisabled)
		}
	}
	return on
}

// sameWorkflows reports that read, which knows no times, tells what known does.
func sameWorkflows(known, read []forge.Workflow) bool {
	return len(known) == len(read) && !slices.ContainsFunc(known, func(k forge.Workflow) bool {
		k.OffSince = time.Time{}
		return !slices.Contains(read, k)
	})
}

func replaceWorkflows(ctx context.Context, tx *sqlitestore.Tx, site, repository int64, off sql.NullInt64, read []forge.Workflow) error {
	if _, err := tx.ExecContext(ctx, `delete from workflows where site = ? and repository = ?`, site, repository); err != nil {
		return err
	}
	for i := range read {
		w := &read[i]
		// A list that changes while it is read can name one twice.
		if _, err := tx.ExecContext(ctx, `insert into workflows(site, repository, id, path, name, url, state) values(?, ?, ?, ?, ?, ?, ?)
			on conflict(site, repository, id) do update set path = excluded.path, name = excluded.name, url = excluded.url, state = excluded.state`,
			site, repository, w.ID, w.Path, w.Name, w.URL, w.State); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `delete from workflow_off_since where site = ?1 and repository = ?2
		and workflow not in (select id from workflows where site = ?1 and repository = ?2 and state = 'off_inactivity')`, site, repository); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `insert into workflow_off_since(site, repository, workflow, since_at)
		select site, repository, id, ?3 from workflows where site = ?1 and repository = ?2 and state = 'off_inactivity' on conflict do nothing`, site, repository, off)
	return err
}

// Workflows are those of the site's repositories in use, and when each
// repository's were last listed.
func (s *Store) Workflows(ctx context.Context, site int64) (all []forge.Workflow, listed map[int64]time.Time, err error) {
	err = s.db.Read(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
		all, listed, err = workflowsOf(ctx, tx, site)
		return err
	})
	return all, listed, err
}

func workflowsOf(ctx context.Context, tx *sqlitestore.Tx, site int64) ([]forge.Workflow, map[int64]time.Time, error) {
	all, err := sqlitestore.All(ctx, tx, func(r *sql.Rows) (forge.Workflow, error) { return scanWorkflow(r) }, `select `+workflowColumns+` join repositories r on r.site = w.site and r.number = w.repository and not r.archived and not r.left_out where w.site = ?`, site)
	if err != nil {
		return nil, nil, err
	}
	listed := map[int64]time.Time{}
	err = sqlitestore.Each(ctx, tx, func(r *sql.Rows) error {
		var repository int64
		var at sql.NullInt64
		failed := r.Scan(&repository, &at)
		listed[repository] = timeOf(at)
		return failed
	}, `select number, workflows_at from repositories where site = ? and workflows_at is not null and not archived and not left_out`, site)
	return all, listed, err
}
