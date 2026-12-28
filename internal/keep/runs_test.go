package keep_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
)

func ran(id int64, branch string, v forge.Verdict, by forge.Trigger) forge.Run {
	return forge.Run{
		Created: at(1), Started: at(2), Workflow: "ci.yaml", Name: "ci", Branch: branch, Head: "a1", URL: "https://github.com/me/app/actions/runs/1",
		Trigger: by, Verdict: v, RepoID: 11, ID: id, Waiting: v == forge.VerdictPending,
	}
}

// app is repository 11 of connection first.
func app(t *testing.T, s *keep.Store, site, first int64) {
	t.Helper()
	repo := forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main"}
	if err := s.SaveRepositories(t.Context(), site, first, "me", at(0), true, []forge.Repo{repo}); err != nil {
		t.Fatalf("SaveRepositories = %v", err)
	}
}

func TestRunsComeBackAsTheyWereSaved(t *testing.T) {
	s, site, first, second := store(t)
	app(t, s, site, first)
	const pass, pending = forge.VerdictPassing, forge.VerdictPending
	all := []forge.Run{
		ran(1, "main", pass, forge.TriggerOther), ran(2, "v1.2.3", pending, forge.TriggerOther), ran(3, "next", pass, forge.TriggerOther),
		ran(4, "main", pending, forge.TriggerPullRequest),
	}
	saved := func(asked time.Time, runs ...forge.Run) int64 {
		t.Helper()
		n, err := s.SaveRuns(t.Context(), site, asked, runs)
		if err != nil {
			t.Fatalf("SaveRuns = %v", err)
		}
		return n
	}
	if n := saved(at(5), all...); n != 4 {
		t.Errorf("SaveRuns wrote %d, want 4", n)
	}
	if n := saved(at(6), all...); n != 0 {
		t.Errorf("SaveRuns of the same wrote %d, want 0", n)
	}
	older, newer := all[0], all[0]
	older.Verdict, newer.Verdict = forge.VerdictCancelled, forge.VerdictFailing
	if n := saved(at(9), newer) + saved(at(8), older); n != 1 {
		t.Errorf("a newer and then an older answer wrote %d, want 1", n)
	}
	all[0] = newer
	judging, err := s.JudgingRuns(t.Context(), first)
	if err != nil || !reflect.DeepEqual(judging, all[:2]) {
		t.Errorf("JudgingRuns = %+v, %v, want the default branch's and the version's own", judging, err)
	}
	held, err := s.PendingRuns(t.Context(), first)
	if err != nil || !reflect.DeepEqual(held, []forge.Run{all[1], all[3]}) {
		t.Errorf("PendingRuns = %+v, %v, want runs 2 and 4", held, err)
	}
	if others, err := s.PendingRuns(t.Context(), second); err != nil || len(others) != 0 {
		t.Errorf("another connection's PendingRuns = %+v, %v, want none", others, err)
	}
	if err := s.DropRun(t.Context(), site, 11, 2); err != nil {
		t.Fatal(err)
	}
	if held, _ = s.PendingRuns(t.Context(), first); slices.ContainsFunc(held, func(r forge.Run) bool { return r.ID == 2 }) {
		t.Error("run 2 is still there")
	}
}

func TestARepositoryThatLeavesTakesItsRuns(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	if _, err := s.SaveRuns(t.Context(), site, at(1), []forge.Run{ran(1, "main", forge.VerdictPassing, forge.TriggerOther)}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRunWalk(t.Context(), site, first, 11, at(3)); err != nil {
		t.Fatal(err)
	}
	if walks, err := s.RunWalks(t.Context(), first); err != nil || !walks[11].Equal(at(3)) {
		t.Errorf("RunWalks = %v, %v, want repository 11 from %v", walks, err, at(3))
	}
	// A list that was cut takes nothing away.
	if err := s.SaveRepositories(t.Context(), site, first, "me", at(4), false, nil); err != nil || rows(t, s, "runs") != 1 {
		t.Errorf("after a cut list: %v, %d runs, want 1", err, rows(t, s, "runs"))
	}
	if err := s.SaveRepositories(t.Context(), site, first, "me", at(5), true, nil); err != nil {
		t.Fatal(err)
	}
	if n := rows(t, s, "repositories") + rows(t, s, "runs") + rows(t, s, "run_walks"); n != 0 {
		t.Errorf("%d rows are left of a repository that is gone", n)
	}
}

func TestReadsKeepTheFirstAndTheLastWholeTime(t *testing.T) {
	s, _, first, _ := store(t)
	for _, r := range []struct {
		at  int
		cut string
	}{{1, "timeout"}, {2, ""}, {3, ""}, {5, "timeout"}, {4, ""}} {
		if err := s.SaveRead(t.Context(), first, "x", at(r.at), r.cut); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Reads(t.Context(), first)
	if want := (keep.Read{Asked: at(5), FirstWhole: at(2), Whole: at(3), Cut: "timeout"}); err != nil || got["x"] != want {
		t.Errorf("Reads = %+v, %v, want %+v", got["x"], err, want)
	}
}
