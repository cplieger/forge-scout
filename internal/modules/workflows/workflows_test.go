package workflows_test

import (
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/modules/workflows"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/forgeapi/v3/gitlab/gitlabtest"
)

func TestWorkflowsAndTheNewestRunOfAQuietOne(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 1})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 1, Kind: forgeapi.OwnerUser}, DefaultBranch: "main"})
	for id, state := range map[int64]string{5: "active", 6: "disabled_inactivity", 7: "deleted", 8: "disabled_manually"} {
		f.Actions.AddWorkflow("me/app", &githubtest.Workflow{ID: id, Name: state, Path: ".github/workflows/" + state + ".yaml", State: state})
	}
	old := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for id, conclusion := range map[int64]string{1: "success", 2: "failure"} {
		at := old.Add(time.Duration(id) * time.Hour)
		f.Actions.AddRun(&githubtest.WorkflowRun{
			Repo: "me/app", RepoID: 11, ID: id, RunNumber: id, WorkflowID: 6, Path: ".github/workflows/disabled_inactivity.yaml", HeadBranch: "main",
			Event: "schedule", Status: "completed", Conclusion: conclusion, CreatedAt: at, UpdatedAt: at,
		})
	}
	r, err := sites.NewReader(t.Context(), f.Client(t, "ghp_test"))
	if err != nil {
		t.Fatalf("NewReader = %v", err)
	}
	if !workflows.Offered(r.Client()) {
		t.Fatal("GitHub's workflows are not offered")
	}
	repos := r.Repositories(t.Context(), []string{"me"})[0].Rows
	list := workflows.Source{}.List(t.Context(), r, repos)[0]
	got := map[int64]forge.WorkflowState{}
	var quiet forge.Workflow
	for _, w := range list.Rows {
		got[w.ID] = w.State
		if w.ID == 6 {
			quiet = w
		}
		if w.RepoID != 11 {
			t.Errorf("workflow %d belongs to repository %d", w.ID, w.RepoID)
		}
	}
	if !list.Whole() || len(got) != 4 || got[5] != forge.WorkflowOn || got[6] != forge.WorkflowOffInactivity || got[7] != forge.WorkflowDeleted || got[8] != forge.WorkflowOther {
		t.Errorf("List = %v (cut %q)", got, list.Cut)
	}
	newest := workflows.Source{}.Newest(t.Context(), r, []sites.WorkflowAsk{{Repo: repos[0], Workflow: quiet}})[0]
	if !newest.Whole() || len(newest.Rows) != 2 || newest.Rows[0].RepoID != 11 || newest.Rows[0].Workflow != quiet.Path {
		t.Errorf("Newest = %+v (cut %q), want both old runs", newest.Rows, newest.Cut)
	}
}

func TestOnlyGitHubHasWorkflows(t *testing.T) {
	f := gitlabtest.New(t)
	f.SetUser(&gitlabtest.User{Username: "me", ID: 1})
	if workflows.Offered(f.Client(t, "glpat-test")) {
		t.Error("GitLab has no workflow definitions to list")
	}
}
