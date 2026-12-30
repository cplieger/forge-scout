package poll

import (
	"context"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/sites"
)

// WorkflowSource reads what only a site with workflow definitions tells.
type WorkflowSource interface {
	// List reads the workflows of each repository.
	List(ctx context.Context, r *sites.Reader, repos []forge.Repo) []sites.List[forge.Workflow]
	// Newest reads the newest ended runs of each workflow.
	Newest(ctx context.Context, r *sites.Reader, asks []sites.WorkflowAsk) []sites.List[forge.Run]
}

// ReadWorkflows reads which workflows there are, and with quiet the newest
// runs of those of which no judged run is known: they ran last before the
// reading of the runs began.
func (c *Connection) ReadWorkflows(ctx context.Context, now time.Time, quiet bool, told *Told) error {
	if c.Workflows == nil {
		return nil
	}
	repos, err := c.Store.Repositories(ctx, c.ID)
	if err != nil {
		return err
	}
	repos = inAnyOrder(slices.DeleteFunc(repos, func(r forge.Repo) bool { return r.Unread() }))
	if err := c.listWorkflows(ctx, told, repos); err != nil || !quiet {
		return err
	}
	return c.quietRuns(ctx, now, told, repos)
}

func (c *Connection) listWorkflows(ctx context.Context, told *Told, repos []forge.Repo) error {
	for i, l := range c.Workflows.List(ctx, c.Reader, repos) {
		if l.Whole() {
			if err := c.Store.SaveWorkflows(ctx, c.Site, repos[i].ForgeID, l.Asked, l.Rows); err != nil {
				return err
			}
		}
		if err := c.read(ctx, told, keep.WorkflowsOf(l.Of), l.Asked, l.Whole(), l.Cut); err != nil {
			return err
		}
	}
	return nil
}

func (c *Connection) quietRuns(ctx context.Context, now time.Time, told *Told, repos []forge.Repo) error {
	all, _, err := c.Store.Workflows(ctx, c.Site)
	if err != nil {
		return err
	}
	judging, err := c.Store.JudgingRuns(ctx, c.ID)
	if err != nil {
		return err
	}
	asks := quietOnes(all, judging, repos)
	for i, l := range c.Workflows.Newest(ctx, c.Reader, asks) {
		judges := slices.DeleteFunc(l.Rows, func(r forge.Run) bool {
			return !judged(&r, asks[i].Repo.Counting()...) || now.Sub(r.Started) > needs.FailureLife
		})
		if err := c.saveRuns(ctx, told, l.Asked, judges, &l.Cut); err != nil {
			return err
		}
		if l.Cut != "" {
			told.cut("newest runs "+l.Of, l.Cut)
		}
	}
	return nil
}

// quietOnes are the workflows in use of repos without a run in judging that
// judges one of the branches that count.
func quietOnes(all []forge.Workflow, judging []forge.Run, repos []forge.Repo) []sites.WorkflowAsk {
	type line struct {
		workflow, branch string
		repo             int64
	}
	of, known := map[int64]*forge.Repo{}, map[line]bool{}
	for i := range repos {
		of[repos[i].ForgeID] = &repos[i]
	}
	for i := range judging {
		r := &judging[i]
		if repo := of[r.RepoID]; repo != nil && judged(r, repo.Counting()...) {
			known[line{r.Workflow, r.Branch, r.RepoID}] = true
		}
	}
	var asks []sites.WorkflowAsk
	for i := range all {
		w := &all[i]
		if repo := of[w.RepoID]; repo != nil && w.State != forge.WorkflowDeleted && slices.ContainsFunc(repo.Counting(), func(b string) bool { return !known[line{w.Path, b, w.RepoID}] }) {
			asks = append(asks, sites.WorkflowAsk{Repo: *repo, Workflow: *w})
		}
	}
	return asks
}

// judged reports a run that passed or failed on one of branches or for a version.
func judged(r *forge.Run, branches ...string) bool {
	return r.Trigger == forge.TriggerOther && (slices.Contains(branches, r.Branch) || r.Version()) && (r.Verdict == forge.VerdictPassing || r.Verdict == forge.VerdictFailing)
}
