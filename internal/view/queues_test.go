package view

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore/storetest"
)

func TestHowFullTheQueuesAre(t *testing.T) {
	at := func(hour int) time.Time { return time.Date(2026, 12, 30, hour, 0, 0, 0, time.UTC) }
	in := func(repo, branch string, state forge.PlaceState, hour int) keep.ListedPlace {
		return keep.ListedPlace{Web: "s", Repo: repo, Branch: branch, State: state, Entered: at(hour)}
	}
	left := func(repo string, merged bool) keep.Departure {
		return keep.Departure{Web: "s", Repo: repo, Branch: "main", Merged: merged, Left: at(1)}
	}
	v := &View{Unread: func(_ string, r *forge.Repo) bool { return r.Path == "me/hidden" }}
	places := []keep.ListedPlace{in("me/app", "main", forge.PlaceChecking, 9), in("me/app", "main", forge.PlaceWaiting, 8), in("me/app", "next", "odd", 7), in("me/hidden", "main", forge.PlaceWaiting, 6)}
	gone := []keep.Departure{left("me/app", true), left("me/app", false), left("me/app", true), left("me/quiet", true), left("me/hidden", true)}
	for q, want := range map[Of]string{
		{}:                "me/app main 2 08 2 1, me/app next 1 07 0 0, me/quiet main 0 - 1 0, ",
		{Q: "next"}:       "me/app next 1 07 0 0, ",
		{Owner: "nobody"}: "",
	} {
		got := ""
		rows := v.queueRows(places, gone, &q)
		for i := range rows {
			r := &rows[i]
			oldest := "-"
			if r.OldestAt != nil {
				oldest = r.OldestAt.Format("15")
			}
			got += fmt.Sprint(r.Repository, " ", r.Branch, " ", r.InLine, " ", oldest, " ", r.Merged, " ", r.Dropped, ", ")
			if s := r.States; r.Branch == "main" && r.InLine > 0 && s != (QueueStates{Waiting: 1, Checking: 1}) || r.Branch == "next" && s != (QueueStates{Unknown: 1}) {
				t.Errorf("%s %s has them in %+v", r.Repository, r.Branch, s)
			}
		}
		if got != want {
			t.Errorf("with %+v the queues are %q, want %q", q, got, want)
		}
	}
	bounds := []time.Time{at(0), at(1), at(2), at(3)}
	gone[0].Left, gone[1].Left, gone[2].Left, gone[3].Left, gone[4].Left = at(0).Add(-time.Second), at(1), at(2).Add(-1), at(2), at(3)
	lines := departed(gone, bounds)
	if text := fmt.Sprint(lines); text != "[{merged [0 1 1]} {dropped [0 1 0]}]" {
		t.Errorf("the days = %s", text)
	}
	if !unwatched(lines, bounds, []keep.OpenCount{{At: at(0).Add(-1)}, {At: at(1)}, {At: at(3).Add(-1)}}) || fmt.Sprint(lines) != "[{merged [NaN 1 1]} {dropped [NaN 1 0]}]" {
		t.Errorf("with a day nobody looked on = %v", lines)
	}
	if unwatched(lines, bounds[1:], []keep.OpenCount{{At: at(1)}, {At: at(2)}}) {
		t.Error("each of the two days was looked on")
	}
}

// TestTheDaysOfTheQueues has one leave its queue five days ago, a second connection to
// the site since today, and days on which nobody looked.
func TestTheDaysOfTheQueues(t *testing.T) {
	v := &View{Store: keep.New(storetest.DB(t, keep.Parts()...)), Zone: utc, Unread: func(string, *forge.Repo) bool { return false }, Caller: func(context.Context) (int64, string) { return 7, "kim" }}
	c := &keep.Connection{Key: "a", Kind: "github", Web: "https://github.com", Owners: []string{"me"}, Shared: true}
	ago := func(days int) time.Time { return time.Now().UTC().AddDate(0, 0, -days) }
	ask := forge.InQueue{Repo: forge.Repo{ForgeID: 11, Ref: "r", Path: "me/app"}, Numbers: []int{1}}
	if err := v.Store.SaveConnection(t.Context(), c, 0); err != nil {
		t.Fatal(err)
	}
	for i, state := range []forge.PlaceState{forge.PlaceWaiting, ""} {
		if err := v.Store.SavePlaces(t.Context(), c.Site, c.ID, ago(5).Add(time.Duration(i)*time.Second), &ask, []forge.Place{{Number: 1, State: state, Entered: ago(5), Branch: "main", Merged: true}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, days := range []int{6, 5, 4, 1, 0} {
		if err := v.Store.SaveOpen(t.Context(), &keep.OpenCount{At: ago(days), Site: c.Site}); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.Store.SaveConnection(t.Context(), &keep.Connection{Key: "b", Kind: "github", Web: "https://github.com", Owners: []string{"me"}, Shared: true}, 0); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[QueueStatsQuery]string{
		{Days: 7}:                "0 1 0 - - 0 0 not_watched",
		{Days: 2}:                "0 0 ",
		{Days: 7, Owner: "them"}: "0 0 0 - - 0 0 not_watched",
		{Days: 7, Site: "https://git.elsewhere.com"}: "- - - - - - - not_watched",
	} {
		f, err := v.queueStats(t.Context(), httpwire.Call[none, QueueStatsQuery, none, none]{Query: q})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, n := range f.Series[0].Values {
			if n == nil {
				got += "- "
			} else {
				got += fmt.Sprint(*n, " ")
			}
		}
		if f.Read != nil {
			got += f.Read.Reason
		}
		if got != want {
			t.Errorf("%+v: %q, want %q", q, got, want)
		}
	}
}
