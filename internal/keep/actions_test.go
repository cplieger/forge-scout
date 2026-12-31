package keep_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/sqlitestore"
)

// TestWhoMayPushActsFirst has two connections see one repository and one item.
func TestWhoMayPushActsFirst(t *testing.T) {
	for _, tc := range []struct {
		first, second forge.Known
		acts          string
	}{
		{forge.No, forge.Yes, "second"}, {forge.Yes, forge.No, "first"}, {forge.No, forge.NotKnown, "second"}, {forge.NotKnown, forge.Yes, "second"}, {forge.Yes, forge.Yes, "first"},
	} {
		s := open(t)
		var site int64
		h := full(1)
		for _, c := range []struct {
			key  string
			push forge.Known
		}{{"first", tc.first}, {"second", tc.second}} {
			at1 := &keep.Connection{Key: c.key, Kind: "github", Web: "https://github.com", Owners: []string{"me"}, Shared: true}
			if err := s.SaveConnection(t.Context(), at1, 0); err != nil {
				t.Fatal(err)
			}
			site = at1.Site
			repo := forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main", Push: c.push}
			if err := s.SaveRepositories(t.Context(), site, at1.ID, "me", at(0), []forge.Repo{repo}); err != nil {
				t.Fatal(err)
			}
			h.Lost = time.Time{}
			save(t, s, site, at1.ID, []forge.Held{h})
		}
		address := h.Item.Address()
		for of, item := range map[string]*forge.Address{"the item": &address, "the repository": nil} {
			if c, err := s.Actor(t.Context(), keep.Everyone, site, 11, item); err != nil || c.Key != tc.acts {
				t.Errorf("push %v and %v: on %s acts %q, %v, want %s", tc.first, tc.second, of, c.Key, err, tc.acts)
			}
		}
	}
}

// TestNobodyActsOnWhatNobodySees has the only connection lose the item.
func TestNobodyActsOnWhatNobodySees(t *testing.T) {
	s, site, first, _ := store(t)
	h := full(1)
	save(t, s, site, first, []forge.Held{h})
	address := h.Item.Address()
	if c, err := s.Actor(t.Context(), keep.Everyone, site, 11, &address); !errors.Is(err, keep.ErrNoActor) {
		t.Errorf("Actor = %+v, %v, want none", c, err)
	}
}

// TestTheLogForgetsWhatIsOld begins an action 91 days after another.
func TestTheLogForgetsWhatIsOld(t *testing.T) {
	s, site, _, _ := store(t)
	s.KeepActions(90 * 24 * time.Hour)
	for _, day := range []int{0, 89, 91} {
		a := &keep.Action{Began: at(day * 24 * 60), What: "issues.close", Result: keep.Pending, Site: site, ID: int64(day)}
		if err := s.Begin(t.Context(), a); err != nil {
			t.Fatal(err)
		}
		a.Result, a.Ended = keep.Done, a.Began
		if err := s.End(t.Context(), a); err != nil {
			t.Fatal(err)
		}
	}
	if all, err := s.Actions(t.Context(), keep.Everyone); err != nil || len(all) != 2 || !all[1].Began.Equal(at(89*24*60)) {
		t.Errorf("Actions = %+v, %v, want the last two", all, err)
	}
}

// TestFewerDaysWaitForOne has somebody choose 7 days in place of 90 over a line of ten days ago:
// it stays for a day, and is counted as one that goes.
func TestFewerDaysWaitForOne(t *testing.T) {
	s, site, _, _ := store(t)
	begin := func(daysAgo int) {
		t.Helper()
		if err := s.Begin(t.Context(), &keep.Action{Began: time.Now().Add(-time.Duration(daysAgo) * 24 * time.Hour), What: "issues.close", Site: site, ID: int64(daysAgo) + 1}); err != nil {
			t.Fatal(err)
		}
	}
	change := func(query string) {
		t.Helper()
		if err := s.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := tx.ExecContext(ctx, query)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	begin(10)
	change("update actions set result = 'done'")
	change("insert into settingsapi_shorter(section, saved_at) values('history', unixepoch() * 1000)")
	err := s.DB().Read(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		for days, want := range map[int]int{7: 1, 90: 0} {
			if lost, err := keep.Lost(ctx, tx, true, days); err != nil || lost.Count != want || lost.OldestAt.IsZero() != (want == 0) {
				t.Errorf("by %d days %+v goes, %v, want %d", days, lost, err, want)
			}
		}
		lost, err := keep.Lost(ctx, tx, false, 7)
		if lost.Count != 0 {
			t.Errorf("%+v runs go, want none", lost)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	s.KeepActions(7 * 24 * time.Hour)
	for day, what := range []string{"within the day", "a day later, without the one of ten days ago"} {
		begin(day)
		if all, err := s.Actions(t.Context(), keep.Everyone); err != nil || len(all) != 2 {
			t.Errorf("%s %d lines are left, %v, want 2", what, len(all), err)
		}
		change("update settingsapi_shorter set saved_at = saved_at - 90000000")
	}
}

// TestAClosedItemIsFoundWhereItsRepositoryIsToday closes an issue and renames its
// repository.
func TestAClosedItemIsFoundWhereItsRepositoryIsToday(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	a := &keep.Action{Began: at(1), What: "issues.close", Site: site, Kind: "issue", ID: 3, Repo: forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app"}}
	if err := s.Begin(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRepositories(t.Context(), site, first, "me", at(2), []forge.Repo{{ForgeID: 11, Ref: "v1.new", Path: "me/tool", Owner: "me", DefaultBranch: "main"}}); err != nil {
		t.Fatal(err)
	}
	if was, err := s.ClosedAt(t.Context(), keep.Everyone, site, "11", forge.KindIssue, 3); err != nil || was.Repo.Ref != "v1.new" || was.Repo.Path != "me/tool" {
		t.Errorf("ClosedAt = %+v, %v, want the repository as it is called today", was, err)
	}
	if all, err := s.Actions(t.Context(), keep.Everyone); err != nil || all[0].Repo.Path != "me/app" {
		t.Errorf("the log says %+v, %v, want the name it had then", all, err)
	}
}

// TestWhatFailedOnACommit stores runs of two workflows on one commit and of one on
// another.
func TestWhatFailedOnACommit(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	run := func(id int64, workflow, head string, v forge.Verdict, by forge.Trigger) forge.Run {
		r := ran(id, "f", v, by)
		r.Workflow, r.Head = workflow, head
		return r
	}
	const fails, passes, pull, push = forge.VerdictFailing, forge.VerdictPassing, forge.TriggerPullRequest, forge.TriggerPush
	if _, err := s.SaveRuns(t.Context(), site, at(3), []forge.Run{
		run(7, "deploy", "a1", fails, push), run(8, "deploy", "a1", passes, forge.TriggerManual),
		run(1, "ci", "a1", fails, pull), run(2, "ci", "a1", fails, pull), run(3, "ci", "a1", fails, push), run(4, "lint", "a1", fails, pull), run(5, "lint", "a1", passes, pull), run(6, "ci", "b2", fails, pull),
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.FailedRuns(t.Context(), site, 11, "a1"); err != nil || !slices.Equal(got, []int64{2, 3}) {
		t.Errorf("FailedRuns = %v, %v, want the newest of each that failed", got, err)
	}
}

// TestAnActionWaitsForTheOneBefore begins one while another has not ended, on the
// same pull request under a new name of its repository, and on others.
func TestAnActionWaitsForTheOneBefore(t *testing.T) {
	s, site, _, _ := store(t)
	action := func(repository int64, ref string, number int64) *keep.Action {
		return &keep.Action{Began: at(1), What: "pulls.merge", Site: site, Kind: "pull_request", ID: number, Repo: forge.Repo{ForgeID: repository, Ref: ref}}
	}
	first := action(11, "v1.a", 2)
	if err := s.Begin(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		next  *keep.Action
		waits bool
	}{
		"the same":                     {action(11, "v1.a", 2), true},
		"under a new name":             {action(11, "v1.b", 2), true},
		"another one":                  {action(11, "v1.a", 3), false},
		"another repository":           {action(12, "v1.c", 2), false},
		"two repositories unnumbered":  {action(0, "v1.d", 2), false},
		"another one without a number": {action(0, "v1.e", 2), false},
	} {
		err := s.Begin(t.Context(), tc.next)
		if e, ok := errors.AsType[*keep.UnderWayError](err); ok != tc.waits || !ok && err != nil || ok && (e.Number != first.Number || !e.Began.Equal(at(1))) {
			t.Errorf("%s: Begin = %v, want it to wait: %v", name, err, tc.waits)
		}
	}
}
