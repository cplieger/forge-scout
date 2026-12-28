package poll_test

import (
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
