package poll_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/sqlitestore"
)

func workflowRun(f *githubtest.Fake, id int64, created time.Time, status, conclusion string) {
	f.Actions.AddRun(&githubtest.WorkflowRun{
		Repo: "me/app", RepoID: 11, ID: id, RunNumber: id, WorkflowID: 5, Path: ci, Name: "ci", HeadBranch: "main",
		HeadSHA: "a1", Event: "push", Status: status, Conclusion: conclusion, CreatedAt: created, UpdatedAt: created,
	})
}

func TestRunsOverSeveralRounds(t *testing.T) {
	f, c := home(t)
	hour := func(h int) time.Time { return began.Add(time.Duration(h) * time.Hour) }
	workflowRun(f, 1, hour(-60), "completed", "failure")
	workflowRun(f, 2, hour(-50), "in_progress", "")
	workflowRun(f, 3, hour(-2), "completed", "cancelled")
	read := func(now time.Time) (told poll.Told, verdicts map[int64]forge.Verdict) {
		t.Helper()
		if err := c.Repositories(t.Context(), &told); err != nil {
			t.Fatal(err)
		}
		if err := c.Runs(t.Context(), now, false, &told); err != nil {
			t.Fatalf("Runs = %v", err)
		}
		all, err := c.Store.JudgingRuns(t.Context(), c.ID)
		if err != nil {
			t.Fatal(err)
		}
		verdicts = map[int64]forge.Verdict{}
		for i := range all {
			verdicts[all[i].ID] = all[i].Verdict
		}
		return told, verdicts
	}
	told, got := read(hour(0))
	if told.Runs != 3 || told.RunsAsked != 0 || len(got) != 3 || len(told.Cut) != 0 {
		t.Fatalf("the first reading: %+v and %v, want three runs and nothing asked for", told, got)
	}
	walks, err := c.Store.RunWalks(t.Context(), c.ID)
	if err != nil || !walks[11].Equal(hour(-3)) {
		t.Errorf("RunWalks = %v, %v, want an hour before the newest run", walks, err)
	}
	// The same site an hour later: run 2 has passed, which no list from then on
	// tells, and run 1, started again, has too.
	f, c.Reader = gitHub(t, "app")
	workflowRun(f, 1, hour(-60), "completed", "success")
	workflowRun(f, 2, hour(-50), "completed", "success")
	workflowRun(f, 3, hour(-2), "completed", "cancelled")
	told, got = read(hour(1))
	if told.Runs != 2 || told.RunsAsked != 2 || got[1] != forge.VerdictPassing || got[2] != forge.VerdictPassing {
		t.Errorf("an hour later: %+v and %v, want runs 1 and 2 asked for and passing", told, got)
	}
	if told, _ = read(hour(2)); told.Runs != 0 || told.RunsAsked != 0 {
		t.Errorf("a round without news: %+v, want nothing", told)
	}
	// A run its site has deleted leaves.
	f, c.Reader = gitHub(t, "app")
	workflowRun(f, 4, hour(-1), "in_progress", "")
	read(hour(3))
	f, c.Reader = gitHub(t, "app")
	workflowRun(f, 9, hour(5), "completed", "success")
	read(hour(6))
	if told, got = read(hour(7)); got[4] != "" {
		t.Errorf("run 4 is still held after its site lost it: %+v, %v", told, got)
	}
}

func TestAFailureStaysWhileItsRunIsRepeated(t *testing.T) {
	f, c := home(t)
	step := func(minute int, status, conclusion string) []keep.Waits {
		t.Helper()
		f.Actions.AddRun(&githubtest.WorkflowRun{
			Repo: "me/app", RepoID: 11, ID: 1, RunNumber: 1, WorkflowID: 5, Path: ci, Name: "ci", HeadBranch: "main", HeadSHA: "a1", Event: "push",
			Status: status, Conclusion: conclusion, CreatedAt: began, StartedAt: at(minute), UpdatedAt: at(minute),
		})
		_, all := turn(t, c, minute)
		return all
	}
	for i, s := range []struct {
		status, conclusion string
		waits              int
	}{{"completed", "failure", 1}, {"in_progress", "", 1}, {"completed", "cancelled", 1}, {"in_progress", "", 1}, {"completed", "success", 0}} {
		all := step(i+1, s.status, s.conclusion)
		if len(all) != s.waits {
			t.Errorf("step %d, %s %s: %+v, want %d waiting", i, s.status, s.conclusion, all, s.waits)
		}
	}
}

// Two forks can call their branch alike, and a request that is closed asks for
// nothing any more.
func TestEachRequestsRunIsAskedForByItself(t *testing.T) {
	f, c := home(t)
	waits := func(first, second string) (runs []int64) {
		t.Helper()
		for id, head := range map[int64]string{1: "a1", 2: "b2", 3: "c3"} {
			state := map[bool]string{true: "OPEN", false: "CLOSED"}[id != 3]
			f.Pulls.Add("me/app", &githubtest.PullRequest{Number: int(id), Title: "t", Author: "her", AuthorType: "User", State: state, HeadRef: "patch-1", HeadSHA: head, BaseRef: "main", CreatedAt: began, UpdatedAt: began})
			run := &githubtest.WorkflowRun{
				Repo: "me/app", RepoID: 11, ID: id, RunNumber: id, WorkflowID: 5, Path: ci, Name: "ci", HeadBranch: "patch-1", HeadSHA: head,
				Event: "pull_request", Status: "completed", Conclusion: "action_required", CreatedAt: began, UpdatedAt: began,
			}
			if how := map[int64]string{1: first, 2: second}[id]; how != "" {
				run.Conclusion = how
			}
			f.Actions.AddRun(run)
		}
		// A newer run on the branch, so that no list from here on names the others.
		workflowRun(f, 9, began.Add(5*time.Hour), "completed", "success")
		_, all := turn(t, c, 1)
		var told poll.Told
		if err := c.Runs(t.Context(), at(1), false, &told); err != nil || told.RunsAsked > 2 {
			t.Errorf("Runs = %+v, %v, want no run of the closed request asked for", told, err)
		}
		for i := range all {
			if all[i].Reason == needs.RunWaiting {
				runs = append(runs, all[i].Run)
			}
		}
		slices.Sort(runs)
		return runs
	}
	if got := waits("", ""); !slices.Equal(got, []int64{1, 2}) {
		t.Fatalf("runs %v wait, want those of the two open requests", got)
	}
	f, c.Reader = gitHub(t, "app")
	if got := waits("success", ""); !slices.Equal(got, []int64{2}) {
		t.Errorf("after the first was let go and passed runs %v wait, want the second one's", got)
	}
}

func TestAWalkThatWasCutIsReadFromWhereItBegan(t *testing.T) {
	f, c := home(t)
	workflowRun(f, 1, began, "completed", "success")
	turn(t, c, 1)
	before, err := c.Store.RunWalks(t.Context(), c.ID)
	if err != nil || len(before) != 1 {
		t.Fatalf("Setup: RunWalks = %v, %v", before, err)
	}
	f, c.Reader = gitHub(t, "app")
	for id := range int64(120) {
		workflowRun(f, 200-id, began.Add(time.Duration(200-id)*time.Hour), "completed", "success")
	}
	c.Reader = refusing(t, f, "ListRuns", 1)
	var told poll.Told
	if err := c.Runs(t.Context(), at(1), false, &told); err != nil || told.Runs != 100 || len(told.Cut) != 1 {
		t.Fatalf("Setup: Runs = %+v, %v, want the first page alone", told, err)
	}
	after, err := c.Store.RunWalks(t.Context(), c.ID)
	if err != nil || !after[11].Equal(before[11]) {
		t.Errorf("RunWalks = %v, %v, want still %v", after, err, before)
	}
}

func TestAnOldRunStartedAgainIsFoundOnceADay(t *testing.T) {
	f, c := home(t)
	workflowRun(f, 1, began.Add(-48*time.Hour), "completed", "success")
	workflowRun(f, 2, began, "completed", "success")
	if _, all := turn(t, c, 1); len(all) != 0 {
		t.Fatalf("Setup: %+v waits", all)
	}
	f, c.Reader = gitHub(t, "app")
	f.Actions.AddRun(&githubtest.WorkflowRun{
		Repo: "me/app", RepoID: 11, ID: 1, RunNumber: 1, WorkflowID: 5, Path: ci, Name: "ci", HeadBranch: "main", HeadSHA: "a1", Event: "push",
		Status: "completed", Conclusion: "failure", CreatedAt: began.Add(-48 * time.Hour), StartedAt: began.Add(time.Hour), UpdatedAt: began.Add(time.Hour),
	})
	workflowRun(f, 2, began, "completed", "success")
	if _, all := turn(t, c, 90); len(all) != 0 {
		t.Fatalf("Setup: a round already finds it: %+v", all)
	}
	walks, err := c.Store.RunWalks(t.Context(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Runs(t.Context(), at(91), true, &poll.Told{}); err != nil {
		t.Fatal(err)
	}
	if _, all := turn(t, c, 92); len(all) != 1 || all[0].Reason != needs.WorkflowFailing || all[0].Run != 1 {
		t.Errorf("after the daily reading: %+v, want the failure of run 1", all)
	}
	if after, err := c.Store.RunWalks(t.Context(), c.ID); err != nil || after[11].Before(walks[11]) {
		t.Errorf("RunWalks = %v, %v, want not before %v", after, err, walks)
	}
}

// TestABranchThatAPersonNames has a workflow fail on two branches beside the default
// one, of which a person names one and later none.
func TestABranchThatAPersonNames(t *testing.T) {
	f, c := home(t)
	var named []string
	c.Branches = func(path string) []string {
		if path != "me/app" {
			return nil
		}
		return named
	}
	fails := func(id int64, branch, workflow string) {
		now := time.Now()
		f.Actions.AddRun(&githubtest.WorkflowRun{
			Repo: "me/app", RepoID: 11, ID: id, RunNumber: id, WorkflowID: 5, Path: workflow, Name: "ci", HeadBranch: branch,
			HeadSHA: "a1", Event: "push", Status: "completed", Conclusion: "failure", CreatedAt: now, UpdatedAt: now,
		})
	}
	step := func(what string, minute int, want ...string) {
		t.Helper()
		_, all := turn(t, c, minute)
		got := []string{}
		for i := range all {
			got = append(got, all[i].Branch+" "+all[i].Workflow)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q wait, want %q", what, got, want)
		}
	}
	step("at first", 1)
	fails(1, "next", ci)
	fails(2, "release/1", ci)
	step("while none is named", 2)
	named = []string{"next", "old"}
	step("with the one named", 3, "next "+ci)
	const other = ".github/workflows/other.yaml"
	fails(3, "next", other)
	step("after another failure there", 4, "next "+ci, "next "+other)
	// An ended run of a branch that counts is kept as long as a failure can last.
	if err := c.Store.DropOldRuns(t.Context(), c.Site, time.Now().Add(20*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if all, err := c.Store.Runs(t.Context()); err != nil || len(all) != 2 {
		t.Errorf("20 days later %d runs are kept, %v, want the two of the named branch", len(all), err)
	}
	named = nil
	step("with none named again", 5)
}

// TestTheFirstReadingGoesOnWhereABackupEnds has a run of 20 days ago, which is in no
// backup, and one that would come first in 25.
func TestTheFirstReadingGoesOnWhereABackupEnds(t *testing.T) {
	f, c := home(t)
	then := time.Now().AddDate(0, 0, -20)
	f.Actions.AddRun(&githubtest.WorkflowRun{
		Repo: "me/app", RepoID: 11, ID: 7, RunNumber: 7, WorkflowID: 5, Path: ci, Name: "ci", HeadBranch: "other",
		HeadSHA: "a1", Event: "push", Status: "completed", Conclusion: "success", CreatedAt: then, UpdatedAt: then,
	})
	if err := c.Store.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, `update sites set runs_until = ?`, time.Now().AddDate(0, 0, -25).UnixMilli())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	turn(t, c, 1)
	if all, err := c.Store.Runs(t.Context()); err != nil || len(all) != 1 || all[0].ID != 7 {
		t.Errorf("the runs = %+v, %v, want the one since the backup", all, err)
	}
}
