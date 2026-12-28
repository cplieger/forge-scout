package poll

import (
	"log/slog"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
)

func TestEndings(t *testing.T) {
	noon := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	it := forge.Item{RepoRef: "app", Kind: forge.KindIssue, Number: 1, Why: forge.Why{Owner: true}}
	list := func(minute int, open, ended bool) sites.ItemList {
		l := sites.ItemList{Kind: forge.KindIssue, For: forge.Why{Owner: true}, Asked: noon.Add(time.Duration(minute) * time.Minute)}
		if open {
			l.Rows = []forge.Item{it}
		}
		if ended {
			l.Ended = []forge.Address{it.Address()}
		}
		return l
	}
	for name, tc := range map[string]struct {
		lists          []sites.ItemList
		unknown        bool
		ended, unclear int
	}{
		"closed":                          {lists: []sites.ItemList{list(1, false, true), list(2, false, true)}, ended: 1},
		"closed in one, open in another":  {lists: []sites.ItemList{list(1, true, false), list(2, false, true)}, unclear: 1},
		"closed on one page, open on one": {lists: []sites.ItemList{list(1, true, true)}, unclear: 1},
		"closed before what is stored":    {lists: []sites.ItemList{list(-1, false, true)}},
		"open":                            {lists: []sites.ItemList{list(1, true, false)}},
		"closed, and never known":         {lists: []sites.ItemList{list(1, false, true)}, unknown: true},
	} {
		t.Run(name, func(t *testing.T) {
			known := map[forge.Address]*forge.Held{it.Address(): {Item: it, Asked: noon}}
			if tc.unknown {
				known = nil
			}
			ended, unclear := endings(known, tc.lists)
			if len(ended) != tc.ended || len(unclear) != tc.unclear {
				t.Errorf("endings = %v and unclear %v, want %d and %d", ended, unclear, tc.ended, tc.unclear)
			}
			if tc.unclear > 0 && len(tc.lists[0].Rows) > 0 {
				t.Error("an item in doubt stays in the lists")
			}
		})
	}
}

func TestOnlyAWholeListMovesItsTimeOn(t *testing.T) {
	s, err := keep.Open(t.Context(), t.TempDir(), "4.0.0", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close(t.Context()) })
	c := &Connection{Store: s}
	if c.Site, err = s.Site(t.Context(), "github", "https://github.com"); err != nil {
		t.Fatal(err)
	}
	if c.ID, err = s.Connection(t.Context(), c.Site); err != nil {
		t.Fatal(err)
	}
	noon := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	list := func(of, cut string) sites.ItemList {
		return sites.ItemList{Kind: forge.KindIssue, For: forge.Why{Owner: true}, Of: of, Cut: cut, Asked: noon.Add(time.Hour), Newest: noon}
	}
	lists := []sites.ItemList{list("whole", ""), list("cut", "timeout")}
	for i := range lists {
		if err := s.SaveRead(t.Context(), c.ID, name(&lists[i]), lists[i].Asked, lists[i].Whole(), lists[i].Cut); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.moveOn(t.Context(), lists); err != nil {
		t.Fatal(err)
	}
	reads, err := s.Reads(t.Context(), c.ID)
	if err != nil || !reads["issue owner whole"].Since.Equal(noon.Add(-lag)) || !reads["issue owner cut"].Since.IsZero() {
		t.Errorf("Reads = %+v, %v, want a time for the whole list alone", reads, err)
	}
}
