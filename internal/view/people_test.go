package view

import (
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// TestWhatWaitsForTwoCountsOnce has two people asked about one pull request: the
// statistics count what waits, and not for how many.
func TestWhatWaitsForTwoCountsOnce(t *testing.T) {
	v := &View{Store: keep.New(storetest.DB(t, keep.Part)), LeavesOut: func(string, *forge.Item) bool { return false }, Unread: func(string, *forge.Repo) bool { return false }}
	now := time.Now().UTC().Truncate(time.Millisecond)
	it := forge.Item{RepoRef: "r", Repo: "them/app", RepoID: 11, Kind: forge.KindPullRequest, Number: 1, Author: "her", Why: forge.Why{Review: true}, Robot: forge.No}
	var site int64
	for _, person := range []int64{501, 502} {
		c := &keep.Connection{Key: number(person), Person: person, Kind: "github", Web: "https://github.com"}
		if err := v.Store.SaveConnection(t.Context(), c, 0); err != nil {
			t.Fatal(err)
		}
		if err := v.Store.SaveItems(t.Context(), c.Site, c.ID, []forge.Held{{Item: it, Asked: now}}, nil); err != nil {
			t.Fatal(err)
		}
		site = c.Site
	}
	wait := func(reason needs.Reason, person int64) needs.Waiting {
		return needs.Waiting{Reason: reason, Item: it.Address(), RepoID: 11, Person: person}
	}
	if _, _, err := v.Store.Judge(t.Context(), site, now, func(*keep.Stand) []needs.Waiting {
		return []needs.Waiting{wait(needs.ReviewRequested, 501), wait(needs.ReviewRequested, 502), wait(needs.Assigned, 502)}
	}); err != nil {
		t.Fatal(err)
	}
	if err := v.Count(t.Context(), site); err != nil {
		t.Fatal(err)
	}
	all, err := v.Store.OpenCounts(t.Context(), now.Add(-time.Hour))
	if err != nil || len(all) != 1 || all[0].Pulls != 1 || all[0].Waiting != 2 {
		t.Errorf("what is counted = %+v, %v, want one pull request with two reasons", all, err)
	}
}
