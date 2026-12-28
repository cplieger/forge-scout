package keep_test

import (
	"reflect"
	"testing"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
)

func TestWorkflowsKeepSinceWhenTheyAreOff(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	flow := func(id int64, state forge.WorkflowState) forge.Workflow {
		return forge.Workflow{RepoID: 11, ID: id, Path: "w.yaml", Name: "w", URL: "https://github.com/me/app/actions", State: state}
	}
	at3 := flow(6, forge.WorkflowOffInactivity)
	at3.OffSince = at(3)
	at7 := at3
	at7.OffSince = at(7)
	for _, step := range []struct {
		name       string
		read, want []forge.Workflow
		minute     int
	}{
		{name: "off when the app first looks", minute: 1, read: []forge.Workflow{flow(6, forge.WorkflowOffInactivity)}, want: []forge.Workflow{flow(6, forge.WorkflowOffInactivity)}},
		{name: "on", minute: 2, read: []forge.Workflow{flow(6, forge.WorkflowOn)}, want: []forge.Workflow{flow(6, forge.WorkflowOn)}},
		{name: "off", minute: 3, read: []forge.Workflow{flow(5, forge.WorkflowOn), flow(6, forge.WorkflowOffInactivity)}, want: []forge.Workflow{flow(5, forge.WorkflowOn), at3}},
		{name: "still off, the other one gone", minute: 4, read: []forge.Workflow{flow(6, forge.WorkflowOffInactivity)}, want: []forge.Workflow{at3}},
		{name: "on again", minute: 5, read: []forge.Workflow{flow(6, forge.WorkflowOn)}, want: []forge.Workflow{flow(6, forge.WorkflowOn)}},
		{name: "off again", minute: 7, read: []forge.Workflow{flow(6, forge.WorkflowOffInactivity)}, want: []forge.Workflow{at7}},
		{name: "gone", minute: 8},
	} {
		if err := s.SaveWorkflows(t.Context(), site, 11, at(step.minute), step.read); err != nil {
			t.Fatalf("%s: SaveWorkflows = %v", step.name, err)
		}
		got, listed, err := s.Workflows(t.Context(), site)
		if err != nil || !reflect.DeepEqual(got, step.want) || !listed[11].Equal(at(step.minute)) {
			t.Errorf("%s: Workflows = %+v listed %v, %v, want %+v", step.name, got, listed, err, step.want)
		}
	}
	if n := rows(t, s, "workflow_off_since"); n != 0 {
		t.Errorf("%d times are left of a workflow that is gone", n)
	}
	// A list asked for before the last one changes nothing.
	if err := s.SaveWorkflows(t.Context(), site, 11, at(2), []forge.Workflow{flow(5, forge.WorkflowOn)}); err != nil || rows(t, s, "workflows") != 0 {
		t.Errorf("after an older list: %v and %d workflows, want none", err, rows(t, s, "workflows"))
	}
	// Since when one is off goes with its repository.
	if err := s.SaveWorkflows(t.Context(), site, 11, at(9), []forge.Workflow{flow(6, forge.WorkflowOffInactivity)}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRepositories(t.Context(), site, first, "me", at(10), []forge.Repo{{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main", Archived: true}}); err != nil {
		t.Fatal(err)
	}
	if got, listed, err := s.Workflows(t.Context(), site); err != nil || len(got)+len(listed) != 0 {
		t.Errorf("Workflows of an archived repository = %v, %v, %v, want none", got, listed, err)
	}
	gone, err := s.Repositories(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DropRepositories(t.Context(), site, first, gone, nil); err != nil {
		t.Fatal(err)
	}
	if n := rows(t, s, "workflow_off_since") + rows(t, s, "workflows"); n != 0 {
		t.Errorf("%d rows are left of a repository that is gone", n)
	}
	if got := needs.Workflows([]forge.Workflow{at3, flow(5, forge.WorkflowOther)}); len(got) != 1 || got[0].Reason != needs.WorkflowDisabled || !got[0].Since.Equal(at(3)) {
		t.Errorf("needs.Workflows = %+v, want the one the site switched off", got)
	}
}
