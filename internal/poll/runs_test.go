package poll_test

import (
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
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
		if err := c.Runs(t.Context(), now, &told); err != nil {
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
