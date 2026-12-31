package view

import (
	"fmt"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/keep/keeptest"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/httpwire"
)

// TestTheChartOfWhatIsOpenIsEachPersonsOwn has two people asked about one pull request that
// nobody else sees, beside an issue for everybody. One of them ends their account later.
func TestTheChartOfWhatIsOpenIsEachPersonsOwn(t *testing.T) {
	v := kept(t, &View{Zone: utc, LeavesOut: func(string, *forge.Item) int { return 0 }, Unread: func(string, *forge.Repo) bool { return false }})
	now := time.Now().UTC().Truncate(time.Millisecond)
	it := forge.Item{RepoRef: "r", Repo: "them/app", RepoID: 11, Kind: forge.KindPullRequest, Number: 1, Author: "her", Why: forge.Why{Review: true}, Robot: forge.No}
	const web = "https://github.com"
	all := &keep.Connection{Key: "all", Shared: true, Owners: []string{"me"}, Kind: "github", Web: web}
	if err := v.Store.SaveConnection(t.Context(), all, 0); err != nil {
		t.Fatal(err)
	}
	issue := forge.Item{RepoRef: "a", Repo: "me/app", Owner: "me", RepoID: 12, Kind: forge.KindIssue, Number: 5, Author: "him", Why: forge.Why{Owner: true}, Created: now, Robot: forge.No}
	if err := v.Store.SaveItems(t.Context(), all.Site, all.ID, []forge.Held{{Item: issue, Asked: now}}, nil); err != nil {
		t.Fatal(err)
	}
	theirs := map[int64]*keep.Connection{}
	for _, person := range []int64{501, 502} {
		c := &keep.Connection{Key: number(person), Person: person, Kind: "github", Web: web}
		if err := v.Store.SaveConnection(t.Context(), c, 0); err != nil {
			t.Fatal(err)
		}
		if err := v.Store.SaveItems(t.Context(), c.Site, c.ID, []forge.Held{{Item: it, Asked: now}}, nil); err != nil {
			t.Fatal(err)
		}
		theirs[person] = c
	}
	wait := func(reason needs.Reason, at forge.Address, person int64) needs.Waiting {
		return needs.Waiting{Reason: reason, Item: at, RepoID: 11, Person: person}
	}
	judge := func(waits ...needs.Waiting) {
		t.Helper()
		if _, _, err := v.Store.Judge(t.Context(), all.Site, now, func(*keep.Stand) []needs.Waiting { return append(waits, wait(needs.Idle, issue.Address(), 0)) }); err != nil {
			t.Fatal(err)
		}
	}
	at := it.Address()
	judge(wait(needs.ReviewRequested, at, 501), wait(needs.ReviewRequested, at, 502), wait(needs.Assigned, at, 502))
	sees := func(when string, want map[int64]string) {
		t.Helper()
		if err := v.Count(t.Context(), all.Site); err != nil {
			t.Fatal(err)
		}
		for person, line := range want {
			v.Caller = as(person)
			f, err := v.openStats(t.Context(), httpwire.Call[none, OpenStatsQuery, none, none]{Query: OpenStatsQuery{Counted: Counted{Days: 1}}})
			if err != nil || len(f.Series) != 3 {
				t.Fatalf("the chart = %+v, %v", f, err)
			}
			if got := fmt.Sprintf("%v pulls, %v issues, %v waiting", *f.Series[0].Values[0], *f.Series[1].Values[0], *f.Series[2].Values[0]); got != line {
				t.Errorf("%s %d sees %s, want %s", when, person, got, line)
			}
		}
	}
	const rest = "0 pulls, 1 issues, 1 waiting"
	sees("at first", map[int64]string{501: "1 pulls, 1 issues, 2 waiting", 502: "1 pulls, 1 issues, 3 waiting", 503: rest})
	if _, err := v.Store.RemoveConnection(t.Context(), theirs[502].Key, theirs[502].Binding); err != nil {
		t.Fatal(err)
	}
	judge(wait(needs.ReviewRequested, at, 501))
	sees("later", map[int64]string{501: "1 pulls, 1 issues, 2 waiting", 502: rest, 503: rest})
}

// TestAMuteMovesWithItsReason has Ann mute what is hers alone, which becomes everybody's
// then, as when she names its owner, and is hers alone again. Whoever had muted it is not
// told once more, and nobody else misses it.
func TestAMuteMovesWithItsReason(t *testing.T) {
	const ann, ben = 501, 502
	v := kept(t, &View{LeavesOut: func(string, *forge.Item) int { return 0 }, Unread: func(string, *forge.Repo) bool { return false }})
	now := time.Now().UTC().Truncate(time.Millisecond)
	c := &keep.Connection{Key: "all", Shared: true, Kind: "github", Web: "https://github.com"}
	if err := v.Store.SaveConnection(t.Context(), c, 0); err != nil {
		t.Fatal(err)
	}
	it := forge.Item{RepoRef: "r", Repo: "them/app", RepoID: 11, Kind: forge.KindIssue, Number: 1, Author: "her", Why: forge.Why{Assigned: true}, Robot: forge.No}
	if err := v.Store.SaveItems(t.Context(), c.Site, c.ID, []forge.Held{{Item: it, Asked: now}}, nil); err != nil {
		t.Fatal(err)
	}
	judge := func(persons ...int64) {
		t.Helper()
		waits := make([]needs.Waiting, len(persons))
		for i, person := range persons {
			waits[i] = needs.Waiting{Reason: needs.Assigned, Item: it.Address(), RepoID: 11, Person: person}
		}
		if _, _, err := v.Store.Judge(t.Context(), c.Site, now, func(*keep.Stand) []needs.Waiting { return waits }); err != nil {
			t.Fatal(err)
		}
	}
	one := func(person int64) *waits {
		t.Helper()
		all, err := v.waits(t.Context(), person)
		if err != nil || len(all) != 1 {
			t.Fatalf("for %d waits %+v, %v, want one", person, all, err)
		}
		return &all[0]
	}
	sees := func(when string, want map[int64]bool) {
		t.Helper()
		for person, muted := range want {
			if n := one(person); (n.judged.MutedAt != nil) != muted {
				t.Errorf("%s it is muted for %d: %v, want %v", when, person, !muted, muted)
			}
		}
	}
	judge(ann, ben)
	keeptest.Mute(t, v.Store, &one(ann).Waits)
	sees("while it is theirs", map[int64]bool{ann: true, ben: false})
	judge(0)
	sees("once it is everybody's", map[int64]bool{ann: true, ben: false})
	keeptest.Mute(t, v.Store, &one(ben).Waits)
	sees("muted for everybody", map[int64]bool{ann: true, ben: true})
	judge(ann, ben)
	sees("theirs again", map[int64]bool{ann: true, ben: true})
	if n := len(keeptest.Entries(t, v.Store)); n != 4 {
		t.Errorf("%d entries, want two that wait and two mutes that hold for them", n)
	}
	judge(ben)
	judge(ann, ben)
	sees("asked for once more", map[int64]bool{ann: true, ben: true})
	judge()
	judge(ann, ben)
	sees("anew", map[int64]bool{ann: false, ben: false})
}
