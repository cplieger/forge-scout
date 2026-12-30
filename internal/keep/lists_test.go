package keep_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
)

// TestTheListsShowWhatIsStored fills a site with one of each and reads every
// list.
func TestTheListsShowWhatIsStored(t *testing.T) {
	s, site, first, second := store(t)
	app(t, s, site, first)
	mine, alone := full(1), full(2)
	mine.Item.Why, mine.Item.Labels = forge.Why{Owner: true}, []string{"ui", "a, b"}
	save(t, s, site, first, []forge.Held{mine, alone})
	asked := full(1)
	asked.Item.Why, asked.Item.Labels = forge.Why{Review: true}, mine.Item.Labels
	save(t, s, site, second, []forge.Held{asked})
	old, now, branch := ran(1, "main", forge.VerdictPassing, forge.TriggerOther), ran(2, "main", forge.VerdictFailing, forge.TriggerOther), ran(3, "side", forge.VerdictPassing, forge.TriggerOther)
	old.Started, now.Started, branch.Started = at(1), at(2), at(3)
	if _, err := s.SaveRuns(t.Context(), site, at(4), []forge.Run{old, now, branch}); err != nil {
		t.Fatal(err)
	}
	flows := []forge.Workflow{{RepoID: 11, ID: 5, Path: now.Workflow, Name: "Checks", State: forge.WorkflowOn}, {RepoID: 11, ID: 6, Path: "never.yaml", Name: "Never", State: forge.WorkflowOn}}
	if err := s.SaveWorkflows(t.Context(), site, 11, at(4), flows); err != nil {
		t.Fatal(err)
	}
	finding := forge.Finding{RepoID: 11, Kind: forge.FindingSecret, ID: "a b", Rule: "a key", Severity: forge.SeverityHigh, Leaked: true, URL: "https://github.com/f"}
	if _, _, err := s.SaveFindings(t.Context(), site, 11, forge.FindingSecret, []forge.Finding{finding}, func(*forge.Finding) bool { return true }); err != nil {
		t.Fatal(err)
	}
	line := needs.Waiting{Reason: needs.WorkflowFailing, RepoID: 11, Workflow: now.Workflow, Branch: "main", Run: 2, Since: at(2), Mark: "2"}
	if _, _, err := s.Judge(t.Context(), site, at(5), func(*keep.Stand) []needs.Waiting {
		return []needs.Waiting{
			line,
			{Reason: needs.SecretLeaked, RepoID: 11, Finding: "secret a b"},
			{Reason: needs.Idle, Item: mine.Item.Address(), RepoID: 11},
			{Reason: needs.ReviewRequested, Item: mine.Item.Address(), RepoID: 11},
		}
	}); err != nil {
		t.Fatal(err)
	}

	pulls, err := s.OpenItems(t.Context(), keep.Everyone, forge.KindPullRequest)
	if err != nil || len(pulls) != 2 {
		t.Fatalf("OpenItems = %+v, %v, want both pull requests once", pulls, err)
	}
	p := pulls[0]
	if p.Number != 1 {
		p = pulls[1]
	}
	if p.Web != "https://github.com" || p.At.Repo != "me/app" || p.Site != site || p.Why != (forge.Why{Owner: true, Review: true}) ||
		!reflect.DeepEqual(p.Labels, []string{"a, b", "ui"}) || !reflect.DeepEqual(p.Reasons, []string{"review_requested", "idle"}) {
		t.Errorf("the pull request of two connections = %+v", p)
	}
	if issues, err := s.OpenItems(t.Context(), keep.Everyone, forge.KindIssue); err != nil || len(issues) != 0 {
		t.Errorf("issues = %+v, %v, want none", issues, err)
	}
	if runs, err := s.Runs(t.Context()); err != nil || len(runs) != 3 || runs[0].Repo != "me/app" {
		t.Errorf("Runs = %+v, %v", runs, err)
	}
	all, err := s.AllWorkflows(t.Context())
	if err != nil || len(all) != 2 {
		t.Fatalf("AllWorkflows = %+v, %v", all, err)
	}
	if w := all[0]; w.Name != "Checks" || w.Last != forge.VerdictFailing || !w.LastAt.Equal(at(2)) || !w.Failing.Equal(at(2)) || w.Repo != "me/app" {
		t.Errorf("the failing workflow = %+v", w)
	}
	if w := all[1]; w.Last != "" || !w.LastAt.IsZero() || !w.Failing.IsZero() {
		t.Errorf("the workflow that never ran = %+v", w)
	}
	if f, err := s.AllFindings(t.Context()); err != nil || len(f) != 1 || f[0].Finding != finding || f[0].Repo != "me/app" {
		t.Errorf("AllFindings = %+v, %v", f, err)
	}
	if r, err := s.AllRepositories(t.Context()); err != nil || len(r) != 1 || r[0].Pulls != 2 || r[0].Issues != 0 || r[0].Findings != 1 || r[0].Path != "me/app" {
		t.Errorf("AllRepositories = %+v, %v", r, err)
	}
	waits, err := s.Needs(t.Context(), keep.Everyone)
	if err != nil || len(waits) != 4 {
		t.Fatalf("Needs = %+v, %v", waits, err)
	}
	for i, want := range []struct {
		reason           needs.Reason
		kind, title, url string
	}{
		{needs.SecretLeaked, "finding", "a key", "https://github.com/f"},
		{needs.WorkflowFailing, "workflow", "Checks", now.URL},
		{needs.ReviewRequested, "pull_request", mine.Item.Title, mine.Item.URL},
		{needs.Idle, "pull_request", mine.Item.Title, mine.Item.URL},
	} {
		if n := waits[i]; n.Reason != want.reason || n.Kind != want.kind || n.Title != want.title || n.URL != want.url || n.Repo != "me/app" || n.Web != "https://github.com" {
			t.Errorf("row %d = %+v, want %+v", i, n, want)
		}
	}
}

// TestAnItemThatOneConnectionStillSeesIsNotLost holds one item by two
// connections, of which one or both no longer see it.
func TestAnItemThatOneConnectionStillSeesIsNotLost(t *testing.T) {
	s, site, first, second := store(t)
	h := full(1)
	for i, step := range []struct{ first, second, want time.Time }{
		{second: at(3)},
		{first: at(2), second: at(3), want: at(2)},
	} {
		for connection, lost := range map[int64]time.Time{first: step.first, second: step.second} {
			h.Lost = lost
			save(t, s, site, connection, []forge.Held{h})
		}
		if all, err := s.OpenItems(t.Context(), keep.Everyone, forge.KindPullRequest); err != nil || len(all) != 1 || !all[0].Lost.Equal(step.want) {
			t.Errorf("step %d: OpenItems = %+v, %v, want it lost at %v", i, all, err, step.want)
		}
	}
}

// TestAWorkflowIsJudgedByItsOwnRuns stores a deleted workflow at the path of a
// new one, and a newer run of a pull request whose branch is called like the
// default one.
func TestAWorkflowIsJudgedByItsOwnRuns(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	failed, request := ran(1, "main", forge.VerdictFailing, forge.TriggerOther), ran(2, "main", forge.VerdictPassing, forge.TriggerPullRequest)
	failed.Name, failed.Started, request.Started = "", at(1), at(2)
	if _, err := s.SaveRuns(t.Context(), site, at(3), []forge.Run{failed, request}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveWorkflows(t.Context(), site, 11, at(3), []forge.Workflow{
		{RepoID: 11, ID: 5, Path: failed.Workflow, Name: "Before", State: forge.WorkflowDeleted},
		{RepoID: 11, ID: 6, Path: failed.Workflow, Name: "Checks", State: forge.WorkflowOn},
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Judge(t.Context(), site, at(4), func(*keep.Stand) []needs.Waiting {
		return []needs.Waiting{{Reason: needs.WorkflowFailing, RepoID: 11, Workflow: failed.Workflow, Branch: "main", Run: 1, Mark: "1"}}
	}); err != nil {
		t.Fatal(err)
	}
	if all, err := s.Needs(t.Context(), keep.Everyone); err != nil || len(all) != 1 || all[0].Title != "Checks" {
		t.Errorf("Needs = %+v, %v, want one row, by the name of the workflow of today", all, err)
	}
	all, err := s.AllWorkflows(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i := range all {
		if all[i].Last != forge.VerdictFailing || !all[i].LastAt.Equal(at(1)) {
			t.Errorf("the last run of workflow %d = %s at %v, want the failed one on the default branch", all[i].ID, all[i].Last, all[i].LastAt)
		}
	}
}

// TestHowManyRunsFailedInARow has a workflow fail twice since it last passed, beside runs
// that say nothing of the default branch.
func TestHowManyRunsFailedInARow(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	const fails = forge.VerdictFailing
	runs := []forge.Run{
		ran(1, "main", fails, forge.TriggerPush), ran(2, "main", forge.VerdictPassing, forge.TriggerPush), ran(3, "main", fails, forge.TriggerPush), ran(4, "main", forge.VerdictCancelled, forge.TriggerPush),
		ran(5, "main", fails, forge.TriggerSchedule), ran(6, "main", fails, forge.TriggerPullRequest), ran(7, "next", fails, forge.TriggerPush),
	}
	for i := range runs {
		runs[i].Started = at(i + 1)
	}
	if _, err := s.SaveRuns(t.Context(), site, at(9), runs); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveWorkflows(t.Context(), site, 11, at(9), []forge.Workflow{{RepoID: 11, ID: 5, Path: runs[0].Workflow, Name: "Checks", State: forge.WorkflowOn}}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		waits []needs.Waiting
		want  int
	}{{nil, 0}, {[]needs.Waiting{{Reason: needs.WorkflowFailing, RepoID: 11, Workflow: runs[0].Workflow, Branch: "main", Run: 5, Since: at(3), Mark: "5"}}, 2}} {
		if _, _, err := s.Judge(t.Context(), site, at(9), func(*keep.Stand) []needs.Waiting { return step.waits }); err != nil {
			t.Fatal(err)
		}
		if all, err := s.AllWorkflows(t.Context()); err != nil || len(all) != 1 || all[0].Failures != step.want {
			t.Errorf("the workflow = %+v, %v, want %d failures", all, err, step.want)
		}
	}
}
