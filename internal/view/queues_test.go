package view

import (
	"fmt"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
)

func TestHowFullTheQueuesAre(t *testing.T) {
	at := func(hour int) time.Time { return time.Date(2026, 12, 30, hour, 0, 0, 0, time.UTC) }
	in := func(repo, branch string, state forge.PlaceState, hour int) keep.ListedPlace {
		return keep.ListedPlace{Web: "s", Repo: repo, Branch: branch, State: state, Entered: at(hour)}
	}
	left := func(repo string, merged bool) keep.Departure {
		return keep.Departure{Web: "s", Repo: repo, Branch: "main", Merged: merged, Left: at(1)}
	}
	v := &View{Unread: func(r *forge.Repo) bool { return r.Path == "me/hidden" }}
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
	if text := fmt.Sprint(departed(gone, bounds)); text != "[{merged [0 1 1]} {dropped [0 1 0]}]" {
		t.Errorf("the days = %s", text)
	}
}
