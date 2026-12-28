// Package workflows reads what only GitHub tells about a repository's
// workflows: which there are, which it switched off, and the newest run of
// one that has been quiet for long.
package workflows

import (
	"context"
	"slices"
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

// Source reads workflows for a round.
type Source struct{}

// List reads the workflows of each repository. Of is the repository's
// address.
func (Source) List(ctx context.Context, r *sites.Reader, repos []forge.Repo) []sites.List[forge.Workflow] {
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

// Newest reads the newest ended runs of each workflow, one page of them, and
// where that holds none that says how the default branch is while there are
// more, one page of the default branch's.
func (Source) Newest(ctx context.Context, r *sites.Reader, asks []sites.WorkflowAsk) []sites.List[forge.Run] {
	return sites.Each(asks, func(a sites.WorkflowAsk) sites.List[forge.Run] {
		l := sites.List[forge.Run]{Of: a.Repo.Ref, Asked: time.Now()}
		ref, err := r.Ref(&a.Repo)
		if err != nil {
			return sites.Refused[forge.Run](a.Repo.Ref, err)
		}
		for _, more := range [][]forgeapi.ListOption{nil, {forgeapi.WithBranch(a.Repo.DefaultBranch)}} {
			page, err := actions.ListWorkflowRuns(ctx, r.Client(), ref, strconv.FormatInt(a.Workflow.ID, 10),
				append(more, forgeapi.WithRunState(forgeapi.RunCompleted), forgeapi.WithPageBound(100))...)
			if err != nil {
				return sites.Refused[forge.Run](a.Repo.Ref, err)
			}
			for i := range page.Items {
				l.Rows = append(l.Rows, sites.RunOf(&page.Items[i], a.Repo.ForgeID))
			}
			if page.Next == "" || saysHow(l.Rows, a.Repo.DefaultBranch) {
				break
			}
		}
		return l
	})
}

// saysHow reports that one of runs passed or failed on branch.
func saysHow(runs []forge.Run, branch string) bool {
	return slices.ContainsFunc(runs, func(r forge.Run) bool {
		return r.Trigger == forge.TriggerOther && r.Branch == branch && (r.Verdict == forge.VerdictPassing || r.Verdict == forge.VerdictFailing)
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
