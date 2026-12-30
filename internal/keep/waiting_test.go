package keep_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
)

func TestWhatWaitsKeepsWhenItCameUp(t *testing.T) {
	s, site, first, second := store(t)
	h := full(1)
	h.Quiet = true
	save(t, s, site, first, []forge.Held{h})
	repos := []forge.Repo{{ForgeID: 11, Ref: "v1.a", Path: "me/app", DefaultBranch: "main", Owner: "me"}}
	if err := s.SaveRepositories(t.Context(), site, first, "me", at(1), repos); err != nil {
		t.Fatal(err)
	}
	item := func(r needs.Reason, mark string) needs.Waiting {
		return needs.Waiting{Reason: r, Item: h.Item.Address(), RepoID: 11, Since: at(-5), Mark: mark}
	}
	line := needs.Waiting{Reason: needs.WorkflowFailing, RepoID: 11, Workflow: "ci.yaml", Branch: "main", Run: 7, Since: at(-60), Mark: "7"}
	waits := func(minute int, changes bool, now ...needs.Waiting) []keep.Waits {
		t.Helper()
		n, changed, err := s.Judge(t.Context(), site, at(minute), func(*keep.Stand) []needs.Waiting { return now })
		if err != nil || changed != changes || n != len(now) {
			t.Fatalf("Judge at minute %d = %d, %v, %v, want a change %v", minute, n, changed, err, changes)
		}
		all := waiting(t, s)
		for i := range all {
			all[i].ID = 0
		}
		return all
	}
	want := func(all []keep.Waits, want ...keep.Waits) {
		t.Helper()
		if !reflect.DeepEqual(all, want) {
			t.Errorf("Waits = %+v\nwant %+v", all, want)
		}
	}
	found := time.Time{}
	want(waits(1, true, item(needs.Idle, "a"), line), keep.Waits{Waiting: line, Up: found}, keep.Waits{Waiting: item(needs.Idle, "a"), Up: found})
	want(waits(2, false, line, item(needs.Idle, "a")), keep.Waits{Waiting: line}, keep.Waits{Waiting: item(needs.Idle, "a")})
	later := line
	later.Run = 9
	want(waits(3, true, later, item(needs.ChecksFailing, "a1")), keep.Waits{Waiting: later}, keep.Waits{Waiting: item(needs.ChecksFailing, "a1"), Up: at(3)})
	want(waits(4, true, item(needs.ChecksFailing, "b2")), keep.Waits{Waiting: item(needs.ChecksFailing, "b2"), Up: at(3)})
	want(waits(5, true))

	// What began before the app first read the owner whole is no news, however
	// late it is found. What has no date is news once the repository's runs were
	// read whole.
	if err := s.SaveRead(t.Context(), first, keep.RepositoriesOf("me"), at(6), true, ""); err != nil {
		t.Fatal(err)
	}
	fresh, undated := line, line
	fresh.Since, undated.Since = at(7), time.Time{}
	want(waits(7, true, line), keep.Waits{Waiting: line})
	waits(8, true)
	want(waits(9, true, fresh), keep.Waits{Waiting: fresh, Up: at(9)})
	waits(10, true)
	want(waits(10, true, undated), keep.Waits{Waiting: undated})
	if err := s.SaveRunWalk(t.Context(), site, first, 11, at(0)); err != nil {
		t.Fatal(err)
	}
	waits(10, true)
	want(waits(10, true, undated), keep.Waits{Waiting: undated, Up: at(10)})
	waits(10, true)

	// A reason goes with its item, whoever kept it.
	b := full(1)
	b.Item.Why = forge.Why{Review: true}
	save(t, s, site, second, []forge.Held{b})
	if _, _, err := s.Judge(t.Context(), site, at(11), func(all *keep.Stand) []needs.Waiting {
		if len(all.Items) != 1 || !all.Items[0].Why.Owner || !all.Items[0].Why.Review || all.Items[0].Owner != "me" {
			t.Errorf("Judge is given %+v, want the item once, for what both keep it for", all.Items)
		}
		return []needs.Waiting{item(needs.Ready, "b2")}
	}); err != nil {
		t.Fatal(err)
	}
	save(t, s, site, first, nil, h.Item.Address())
	save(t, s, site, second, nil, h.Item.Address())
	if n := rows(t, s, "waiting"); n != 0 {
		t.Errorf("%d reasons are left of an item that is gone", n)
	}
}

// TestWhatFailedBeforeItsBranchWasNamedIsNoNews names a branch of a repository that is
// read for long, reads it once more, and names another one.
func TestWhatFailedBeforeItsBranchWasNamedIsNoNews(t *testing.T) {
	s, site, first, _ := store(t)
	repo := forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app", DefaultBranch: "main", Owner: "me"}
	read := func(minute int, branches string) {
		t.Helper()
		repo.Branches = branches
		if err := s.SaveRepositories(t.Context(), site, first, "me", at(minute), []forge.Repo{repo}); err != nil {
			t.Fatal(err)
		}
	}
	read(1, "")
	if err := s.SaveRead(t.Context(), first, keep.RepositoriesOf("me"), at(1), true, ""); err != nil {
		t.Fatal(err)
	}
	read(20, "next")
	repo.URL = "https://github.com/me/app"
	read(40, "next")
	for i, tc := range []struct {
		since int
		new   bool
	}{{10, false}, {30, true}} {
		w := needs.Waiting{Reason: needs.WorkflowFailing, RepoID: 11, Workflow: "ci.yaml", Branch: "next", Run: int64(i), Since: at(tc.since), Mark: "7"}
		for _, now := range [][]needs.Waiting{{w}, nil} {
			if _, _, err := s.Judge(t.Context(), site, at(50), func(*keep.Stand) []needs.Waiting { return now }); err != nil {
				t.Fatal(err)
			}
			if all := waiting(t, s); len(all) != len(now) || len(all) == 1 && all[0].Up.IsZero() == tc.new {
				t.Errorf("since minute %d: %+v, want news %v", tc.since, all, tc.new)
			}
		}
	}
	if all, err := s.Repositories(t.Context(), first); err != nil || len(all) != 1 || !slices.Equal(all[0].Counting(), []string{"main", "next"}) {
		t.Errorf("the repository = %+v, %v", all, err)
	}
}

func TestReadyIsNoNewsWhenTheSiteAnswersLate(t *testing.T) {
	s, site, first, _ := store(t)
	h := full(1)
	h.Quiet, h.Item.Mergeable = true, forge.NotKnown
	save(t, s, site, first, []forge.Held{h})
	judge := func(minute int, reasons ...needs.Reason) (up map[needs.Reason]time.Time) {
		t.Helper()
		var now []needs.Waiting
		for _, r := range reasons {
			now = append(now, needs.Waiting{Reason: r, Item: h.Item.Address(), RepoID: 11})
		}
		if _, _, err := s.Judge(t.Context(), site, at(minute), func(*keep.Stand) []needs.Waiting { return now }); err != nil {
			t.Fatal(err)
		}
		all := waiting(t, s)
		up = map[needs.Reason]time.Time{}
		for i := range all {
			up[all[i].Reason] = all[i].Up
		}
		if len(up) != len(reasons) {
			t.Fatalf("minute %d: %v, want %v", minute, up, reasons)
		}
		return up
	}
	judge(1)
	h.Item.Mergeable, h.Asked, h.Quiet = forge.Yes, at(2), false
	save(t, s, site, first, []forge.Held{h})
	if up := judge(3, needs.Ready, needs.Answered); !up[needs.Ready].IsZero() || !up[needs.Answered].Equal(at(3)) {
		t.Errorf("once the site has worked out the merge state: %v, want ready as no news and the answer as news", up)
	}
	judge(4)
	if up := judge(5, needs.Ready); !up[needs.Ready].Equal(at(5)) {
		t.Errorf("ready again later: %v, want news", up)
	}
}

func TestTwoForksWithOneBranchName(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	runs := []forge.Run{ran(1, "patch-1", forge.VerdictPending, forge.TriggerPullRequest), ran(2, "patch-1", forge.VerdictPending, forge.TriggerPullRequest), ran(3, "next", forge.VerdictPending, forge.TriggerOther), ran(4, "next", forge.VerdictPassing, forge.TriggerOther)}
	runs[1].Head = "b2"
	runs[3].Started = at(9)
	if _, err := s.SaveRuns(t.Context(), site, at(9), runs); err != nil {
		t.Fatal(err)
	}
	heads := map[int64]map[string]bool{11: {"a1": true, "b2": true}}
	n, _, err := s.Judge(t.Context(), site, at(9), func(all *keep.Stand) []needs.Waiting { return needs.Runs(nil, needs.HeldRuns(all.Runs, heads)) })
	if err != nil || n != 2 {
		t.Fatalf("Judge = %d, %v, want both requests' runs, and none that a newer run overtook", n, err)
	}
	all := waiting(t, s)
	if len(all) != 2 || all[0].Commit == all[1].Commit {
		t.Fatalf("%+v waits, want one for each commit", all)
	}
	if ok, err := s.Mute(t.Context(), keep.Everyone, all[0].ID, all[0].Mark, "me", at(10)); !ok || err != nil {
		t.Fatalf("Mute = %v, %v", ok, err)
	}
	if all = waiting(t, s); all[0].MutedAt.IsZero() == all[1].MutedAt.IsZero() {
		t.Errorf("%+v waits, want one of the two muted", all)
	}
}

// Two accounts at one site: what one of them may push to can be merged.
func TestOneAccountsRightToPushIsEnough(t *testing.T) {
	s, site, first, second := store(t)
	for connection, push := range map[int64]forge.Known{first: forge.No, second: forge.Yes} {
		repos := []forge.Repo{{ForgeID: 11, Ref: "v1.a", Path: "me/app", DefaultBranch: "main", Owner: "me", Push: push}}
		if err := s.SaveRepositories(t.Context(), site, connection, "me", at(1), repos); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Judge(t.Context(), site, at(2), func(all *keep.Stand) []needs.Waiting {
		if len(all.Repositories) != 1 || all.Repositories[0].Push != forge.Yes {
			t.Errorf("Judge is given %+v, want the repository once, open to a push", all.Repositories)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
