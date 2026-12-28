package poll

import (
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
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
