package poll_test

import (
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/modules/workflows"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

const ci = ".github/workflows/ci.yaml"

func flow(f *githubtest.Fake, id int64, path, state string) {
	f.Actions.AddWorkflow("me/app", &githubtest.Workflow{ID: id, Name: path, Path: path, State: state})
}

func TestWorkflowsInARound(t *testing.T) {
	f, c := home(t)
	c.Workflows = workflows.Source{}
	flow(f, 5, ci, "active")
	flow(f, 6, ".github/workflows/old.yaml", "disabled_inactivity")
	// It failed long before the first reading of the runs begins.
	workflowRun(f, 1, began.Add(-30*24*time.Hour), "completed", "failure")
	waits := func(minute int, quiet bool) []keep.Waits {
		t.Helper()
		var told poll.Told
		if err := c.Repositories(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		if err := c.ReadWorkflows(t.Context(), at(minute), quiet, &told); err != nil {
			t.Fatal(err)
		}
		if len(told.Cut) != 0 {
			t.Errorf("minute %d: cut %v", minute, told.Cut)
		}
		_, all := turn(t, c, minute)
		return all
	}
	all := waits(1, true)
	if len(all) != 2 || all[0].Reason != needs.WorkflowFailing || all[0].Run != 1 || all[1].Reason != needs.WorkflowDisabled || all[1].Workflow != ".github/workflows/old.yaml" {
		t.Fatalf("Waits = %+v, want the failure of a month ago and the workflow GitHub switched off", all)
	}

	// The failing workflow's file is deleted, and the other one runs again.
	f, c.Reader = gitHub(t, "app")
	workflowRun(f, 1, began.Add(-30*24*time.Hour), "completed", "failure")
	flow(f, 6, ".github/workflows/old.yaml", "active")
	if all = waits(2, false); len(all) != 0 {
		t.Errorf("Waits = %+v, want nothing: one workflow is gone and one is on again", all)
	}
}

// The first list of the workflows fails, so that the failure of a month ago and
// what GitHub switched off are found later than everything else.
func TestWhatIsOldIsNoNewsHoweverLateItIsFound(t *testing.T) {
	f, c := home(t)
	c.Workflows = workflows.Source{}
	flow(f, 5, ci, "active")
	flow(f, 6, ".github/workflows/old.yaml", "disabled_inactivity")
	workflowRun(f, 1, began.Add(-30*24*time.Hour), "completed", "failure")
	c.Reader = refusing(t, f, "actions.ListWorkflows", 0)
	both := func(minute int) (cut int, all []keep.Waits) {
		t.Helper()
		var told poll.Told
		if err := c.Repositories(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		if err := c.ReadWorkflows(t.Context(), at(minute), true, &told); err != nil {
			t.Fatal(err)
		}
		_, all = turn(t, c, minute)
		return len(told.Cut), all
	}
	if cut, all := both(1); cut != 1 || len(all) != 0 {
		t.Fatalf("Setup: %d lists were cut and %+v waits, want one and nothing", cut, all)
	}
	c.Reader = refusing(t, f, "none", 0)
	cut, all := both(2)
	if cut != 0 || len(all) != 2 {
		t.Fatalf("Setup: %d lists were cut and %+v waits, want both", cut, all)
	}
	for i := range all {
		if !all[i].Up.IsZero() {
			t.Errorf("%s of %s is called new since %v", all[i].Reason, all[i].Workflow, all[i].Up)
		}
	}
	// A list that is cut takes no workflow away.
	c.Reader = refusing(t, f, "actions.ListWorkflows", 0)
	if _, all = both(3); len(all) != 2 {
		t.Errorf("after a list that failed %+v waits, want both still", all)
	}
	// One that GitHub switches off now is news.
	c.Reader = refusing(t, f, "none", 0)
	flow(f, 7, ".github/workflows/later.yaml", "active")
	both(4)
	flow(f, 7, ".github/workflows/later.yaml", "disabled_inactivity")
	_, all = both(5)
	if i := slices.IndexFunc(all, func(w keep.Waits) bool { return w.Workflow == ".github/workflows/later.yaml" }); i < 0 || !all[i].Up.Equal(at(5)) {
		t.Errorf("%+v waits, want what was switched off just now to be new", all)
	}
}

// TestAQuietBranchThatIsNamed has one of two branches fail twenty days ago, and the
// other pass today.
func TestAQuietBranchThatIsNamed(t *testing.T) {
	for on, other := range map[string]string{"next": "main", "main": "next"} {
		f, c := home(t)
		c.Workflows = workflows.Source{}
		c.Branches = func(string) []string { return []string{"next"} }
		flow(f, 5, ci, "active")
		add := func(id int64, branch, conclusion string, at time.Time) {
			f.Actions.AddRun(&githubtest.WorkflowRun{
				Repo: "me/app", RepoID: 11, ID: id, RunNumber: id, WorkflowID: 5, Path: ci, Name: "ci", HeadBranch: branch,
				HeadSHA: "a1", Event: "push", Status: "completed", Conclusion: conclusion, CreatedAt: at, StartedAt: at, UpdatedAt: at,
			})
		}
		add(1, on, "failure", began.Add(-20*24*time.Hour))
		add(2, other, "success", began.Add(-time.Hour))
		turn(t, c, 1)
		if err := c.ReadWorkflows(t.Context(), at(1), true, &poll.Told{}); err != nil {
			t.Fatal(err)
		}
		if _, all := turn(t, c, 2); len(all) != 1 || all[0].Branch != on {
			t.Errorf("with a failure on %s: %+v waits, want it", on, all)
		}
	}
}
