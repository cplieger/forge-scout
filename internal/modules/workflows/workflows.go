// Package workflows reads what only GitHub tells about a repository's
// workflows: which there are, which it switched off, and the newest run of
// one that has been quiet for long.
package workflows

import (
	"context"
	"strconv"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/actions"
)

// Offered reports whether c's site has workflows to list.
func Offered(c *forgeapi.Client) bool {
	s, _ := actions.Offered(c, actions.FeatureWorkflows)
	return s != forgeapi.SupportNo
}

// List reads the workflows of each repository. Of is the repository's
// address.
func List(ctx context.Context, r *sites.Reader, repos []forge.Repo) []sites.List[forge.Workflow] {
	return sites.Each(repos, func(repo forge.Repo) sites.List[forge.Workflow] {
		ref, err := r.Ref(&repo)
		if err != nil {
			return sites.Refused[forge.Workflow](repo.Ref, err)
		}
		return sites.Walk(ctx, repo.Ref, func(w *actions.Workflow) forge.Workflow { return workflowOf(w, repo.ForgeID) },
			func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[actions.Workflow], error) {
				return actions.ListWorkflows(ctx, r.Client(), ref, opts...)
			})
	})
}

// NewestAsk is one workflow whose newest judged run is sought.
type NewestAsk struct {
	Repo     forge.Repo
	Workflow forge.Workflow
}

// Newest reads the newest ended runs of each workflow, one page of them. They
// hold its newest judged run, unless a hundred later ones judge nothing.
func Newest(ctx context.Context, r *sites.Reader, asks []NewestAsk) []sites.List[forge.Run] {
	return sites.Each(asks, func(a NewestAsk) sites.List[forge.Run] {
		l := sites.List[forge.Run]{Of: a.Repo.Ref, Asked: time.Now()}
		ref, err := r.Ref(&a.Repo)
		if err != nil {
			return sites.Refused[forge.Run](a.Repo.Ref, err)
		}
		page, err := actions.ListWorkflowRuns(ctx, r.Client(), ref, strconv.FormatInt(a.Workflow.ID, 10),
			forgeapi.WithRunState(forgeapi.RunCompleted), forgeapi.WithPageBound(100))
		if err != nil {
			return sites.Refused[forge.Run](a.Repo.Ref, err)
		}
		for i := range page.Items {
			l.Rows = append(l.Rows, sites.RunOf(&page.Items[i], a.Repo.ForgeID))
		}
		return l
	})
}

func workflowOf(w *actions.Workflow, repo int64) forge.Workflow {
	out := forge.Workflow{RepoID: repo, ID: w.ID, Path: w.Path, Name: w.Name, URL: w.WebURL, State: forge.WorkflowOther}
	switch w.State {
	case actions.WorkflowActive:
		out.State = forge.WorkflowOn
	case actions.WorkflowDisabledInactivity:
		out.State = forge.WorkflowOffInactivity
	case actions.WorkflowDeleted:
		out.State = forge.WorkflowDeleted
	}
	return out
}
