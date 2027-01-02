package half_test

import (
	"errors"
	"maps"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
)

var her = forgeapi.Quota{Instance: "https://github.com", Kind: forgeapi.QuotaAccount, ID: 7}

func core(change func(*forgeapi.Attempt)) forgeapi.Attempt {
	a := forgeapi.Attempt{Quota: her, Pool: "core", Estimate: 1, Family: forgeapi.FamilyGitHub}
	if change != nil {
		change(&a)
	}
	return a
}

// call sends one attempt through g and answers whether it was let through.
func call(t *testing.T, g *half.Gate, a forgeapi.Attempt, ans forgeapi.Answer) bool {
	t.Helper()
	h := g.Hook("home")
	if err := h.Before(t.Context(), a); err != nil {
		if !errors.Is(err, half.ErrUsed) {
			t.Fatalf("Before = %v", err)
		}
		return false
	}
	h.After(t.Context(), a, ans)
	return true
}

// told is an answer that cost cost under a limit of ten.
func told(cost int) forgeapi.Answer {
	return forgeapi.Answer{Limit: forgeapi.Limit{Pool: "core", Limit: 10}, Cost: cost, CostKnown: true, Dispatch: forgeapi.DispatchAnswered}
}

func used(g *half.Gate) (sum int) {
	for _, u := range g.Usage() {
		sum += u.Calls
	}
	return sum
}

func TestReadingsStopAtHalfOfAnyHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := &half.Gate{}
		sent := func(n int) (through int) {
			for range n {
				if call(t, g, core(nil), told(1)) {
					through++
				}
			}
			return through
		}
		if n := sent(3); n != 3 {
			t.Fatalf("%d of 3 readings went through", n)
		}
		time.Sleep(50 * time.Minute)
		if n := sent(10); n != 2 {
			t.Fatalf("%d of 10 went through after 3 in the same hour, want 2", n)
		}
		for name, a := range map[string]forgeapi.Attempt{
			"what a person asks for":      core(func(a *forgeapi.Attempt) { a.Person = true; a.Quota.ID = 9 }),
			"another account's reading":   core(func(a *forgeapi.Attempt) { a.Quota.ID = 8 }),
			"a reading on another limit":  core(func(a *forgeapi.Attempt) { a.Pool = "graphql" }),
			"one before the account's id": core(func(a *forgeapi.Attempt) { a.Quota.Kind = forgeapi.QuotaPending }),
		} {
			if !call(t, g, a, forgeapi.Answer{Dispatch: forgeapi.DispatchUnsent}) {
				t.Errorf("%s was refused", name)
			}
		}
		if !call(t, g, core(func(a *forgeapi.Attempt) { a.Person = true }), told(0)) {
			t.Error("what a person asks for was refused at the half")
		}

		// After a restart one answer says the limit again.
		again := &half.Gate{}
		again.Restore(g.Usage())
		if !call(t, again, core(nil), told(0)) || call(t, again, core(nil), told(1)) {
			t.Error("a restart opens the half again")
		}
		time.Sleep(12 * time.Minute)
		if n := sent(10); n != 3 {
			t.Errorf("%d of 10 went through once the first three were an hour old, want 3", n)
		}
	})
}

func TestALimitForAMinuteIsCountedByTheMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g, lab := &half.Gate{}, core(nil)
		told := func(cost int) forgeapi.Answer {
			a := told(cost)
			a.Limit.Per = time.Minute
			return a
		}
		for i := range 6 {
			if through := call(t, g, lab, told(1)); through != (i < 5) {
				t.Errorf("call %d went through: %v", i+1, through)
			}
		}
		time.Sleep(2 * time.Minute)
		if !call(t, g, lab, told(1)) {
			t.Error("a reading was refused two minutes later")
		}
	})
}

func TestWhatACallTakes(t *testing.T) {
	lost := told(0)
	lost.CostKnown, lost.Dispatch = false, forgeapi.DispatchPossible
	for name, tc := range map[string]struct {
		ans  forgeapi.Answer
		want int
	}{
		"its_price":         {told(3), 3},
		"nothing_unchanged": {told(0), 0},
		"lost_on_the_way":   {lost, 2},
		"never_sent":        {forgeapi.Answer{Dispatch: forgeapi.DispatchUnsent}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			g := &half.Gate{}
			call(t, g, core(func(a *forgeapi.Attempt) { a.Estimate = 2 }), tc.ans)
			call(t, g, core(func(a *forgeapi.Attempt) { a.Estimate, a.Op = 2, "ListRuns" }), tc.ans)
			if n := used(g); n != 2*tc.want {
				t.Errorf("%d used, want %d", n, 2*tc.want)
			}
			want := map[half.Taken]int{{Connection: "home", Pool: "core"}: tc.want, {Connection: "home", Pool: "core", Operation: "ListRuns"}: tc.want}
			if got := g.Taken(); !maps.Equal(got, want) {
				t.Errorf("taken %v, want %v", got, want)
			}
		})
	}
}

func TestCallsOnTheirWayCount(t *testing.T) {
	g := &half.Gate{}
	call(t, g, core(nil), told(3))
	h := g.Hook("home")
	for i := range 3 {
		if err := h.Before(t.Context(), core(nil)); (err != nil) != (i == 2) {
			t.Errorf("call %d of three at once: %v, want only the third refused", i+1, err)
		}
	}
}

func TestAReadingSaysThatHalfIsUsed(t *testing.T) {
	f := githubtest.New(t, forgeapi.ProductGitHubCom)
	f.SetUser(&githubtest.User{Login: "me", ID: 7})
	f.AddRepo(&githubtest.Repo{Name: "app", ID: 11, Owner: forgeapi.Owner{Login: "me", ForgeID: 7, Kind: forgeapi.OwnerUser}, DefaultBranch: "main", HasIssues: true})
	f.Issues.Add("me/app", &githubtest.Issue{Number: 1, ID: 1, Title: "one", Author: "me", AuthorType: "User", State: "open"})
	g := &half.Gate{}
	r, err := sites.NewReader(t.Context(), f.Client(t, "ghp_test", forgeapi.WithAttemptHook(g.Hook("home"))))
	if err != nil {
		t.Fatalf("NewReader = %v", err)
	}
	for _, l := range r.Items(t.Context(), []string{"me"}, nil) {
		if !l.Whole() {
			t.Fatalf("Setup: a list was cut by %q", l.Cut)
		}
	}
	kept := g.Usage()
	if len(kept) == 0 {
		t.Fatal("Setup: nothing was counted")
	}
	for i := range kept {
		kept[i].Calls = 2500
	}
	g.Restore(kept)
	for i, l := range r.Items(t.Context(), []string{"me"}, nil) {
		if l.Cut != sites.HalfUsed || len(l.Rows) != 0 {
			t.Errorf("list %d = %d rows, cut by %q, want half_used", i, len(l.Rows), l.Cut)
		}
	}
	ref := forgeapi.RepoRef{Selector: "me/app"}
	if _, err := r.Client().ReadIssue(forgeapi.PersonAction(t.Context(), 1), ref, forgeapi.IssueRef{Number: 1}); err != nil {
		t.Errorf("what a person asks for = %v, want its answer", err)
	}
}

func TestConnectionsShareOneCount(t *testing.T) {
	g := &half.Gate{}
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			h := g.Hook("home")
			for range 50 {
				if err := h.Before(t.Context(), core(nil)); err != nil {
					t.Error(err)
					return
				}
				ans := told(1)
				ans.Limit.Limit = 5000
				h.After(t.Context(), core(nil), ans)
				g.Usage()
			}
		})
	}
	all.Wait()
	if n := used(g); n != 400 {
		t.Errorf("%d calls counted, want 400", n)
	}
}
