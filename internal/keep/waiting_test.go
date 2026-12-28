package keep_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
)

func TestWhatWaitsKeepsWhenItCameUp(t *testing.T) {
	s, site, first, second := store(t)
	h := full(1)
	save(t, s, site, first, []forge.Held{h})
	item := func(r needs.Reason, mark string) needs.Waiting {
		return needs.Waiting{Reason: r, Item: h.Item.Address(), RepoID: 11, Since: at(-5), Mark: mark}
	}
	line := needs.Waiting{Reason: needs.WorkflowFailing, RepoID: 11, Workflow: "ci.yaml", Branch: "main", Run: 7, Since: at(-60), Mark: "7"}
	waits := func(minute int, begins, changes bool, now ...needs.Waiting) []keep.Waits {
		t.Helper()
		changed, err := s.SaveWaiting(t.Context(), site, at(minute), begins, now)
		if err != nil || changed != changes {
			t.Fatalf("SaveWaiting at minute %d = %v, %v, want a change %v", minute, changed, err, changes)
		}
		all, err := s.Waits(t.Context(), site)
		if err != nil {
			t.Fatal(err)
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
	want(waits(1, true, true, item(needs.Idle, "a"), line), keep.Waits{Waiting: line, Up: found}, keep.Waits{Waiting: item(needs.Idle, "a"), Up: found})
	want(waits(2, false, false, line, item(needs.Idle, "a")), keep.Waits{Waiting: line}, keep.Waits{Waiting: item(needs.Idle, "a")})
	later := line
	later.Run = 9
	want(waits(3, false, true, later, item(needs.ChecksFailing, "a1")), keep.Waits{Waiting: later}, keep.Waits{Waiting: item(needs.ChecksFailing, "a1"), Up: at(3)})
	want(waits(4, false, true, item(needs.ChecksFailing, "b2")), keep.Waits{Waiting: item(needs.ChecksFailing, "b2"), Up: at(3)})
	want(waits(5, false, true))

	// A reason goes with its item, whoever kept it.
	waits(6, false, true, item(needs.Ready, "b2"))
	b := full(1)
	b.Item.Why = forge.Why{Review: true}
	save(t, s, site, second, []forge.Held{b})
	all, err := s.SiteItems(t.Context(), site)
	if err != nil || len(all) != 1 || !all[0].Why.Owner || !all[0].Why.Review || all[0].Owner != "me" {
		t.Errorf("SiteItems = %+v, %v, want the item once, for what both keep it for", all, err)
	}
	save(t, s, site, first, nil, h.Item.Address())
	save(t, s, site, second, nil, h.Item.Address())
	if n := rows(t, s, "waiting"); n != 0 {
		t.Errorf("%d reasons are left of an item that is gone", n)
	}
}
