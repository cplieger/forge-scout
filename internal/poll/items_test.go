package poll_test

import (
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
)

var began = time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)

func at(minute int) time.Time { return began.Add(time.Duration(minute) * time.Minute) }

var (
	owner    = forge.Why{Owner: true}
	opened   = forge.Why{Opened: true}
	assigned = forge.Why{Assigned: true}
	review   = forge.Why{Review: true}
)

// pull is pull request n of repository app, as a list for why tells it.
func pull(n int, why forge.Why, edit ...func(*forge.Item)) forge.Item {
	it := forge.Item{
		Kind: forge.KindPullRequest, RepoRef: "app", Number: n, Title: "t", Head: "a1", Checks: forge.VerdictPassing, Mergeable: forge.Yes,
		ChangesRequested: forge.No, Queued: forge.No, Updated: began, Why: why, LastWord: &forge.Word{},
	}
	if why.Owner {
		it.Owner = "me"
	}
	for _, e := range edit {
		e(&it)
	}
	return it
}

func list(why forge.Why, asked int, cut string, rows ...forge.Item) sites.ItemList {
	l := sites.ItemList{Kind: forge.KindPullRequest, For: why, List: sites.List[forge.Item]{Asked: at(asked), Cut: cut, Rows: rows}}
	if why.Owner {
		l.Of = "me"
	}
	return l
}

func held(asked int, items ...forge.Item) map[forge.Address]*forge.Held {
	out := map[forge.Address]*forge.Held{}
	for i := range items {
		out[items[i].Address()] = &forge.Held{Item: items[i], Asked: at(asked)}
	}
	return out
}

func lost(known map[forge.Address]*forge.Held) map[forge.Address]*forge.Held {
	for _, h := range known {
		h.Lost = at(0)
	}
	return known
}

func TestCompare(t *testing.T) {
	unknown := func(i *forge.Item) {
		i.Checks, i.Mergeable, i.ChangesRequested, i.Queued, i.LastWord = forge.VerdictUnknown, forge.NotKnown, forge.NotKnown, forge.NotKnown, nil
	}
	pushed := func(i *forge.Item) { i.Head = "b2" }
	renamed := func(i *forge.Item) { i.Title = "new" }
	type wrote struct {
		n      int
		why    forge.Why
		title  string
		checks forge.Verdict
	}
	for name, tc := range map[string]struct {
		known map[forge.Address]*forge.Held
		lists []sites.ItemList
		write []wrote
		ask   []int
	}{
		"new":                           {nil, []sites.ItemList{list(owner, 1, "", pull(1, owner))}, []wrote{{1, owner, "t", forge.VerdictPassing}}, nil},
		"unchanged is not written":      {held(0, pull(1, owner)), []sites.ItemList{list(owner, 1, "", pull(1, owner))}, nil, nil},
		"changed":                       {held(0, pull(1, owner)), []sites.ItemList{list(owner, 1, "", pull(1, owner, renamed))}, []wrote{{1, owner, "new", forge.VerdictPassing}}, nil},
		"an older question's answer":    {held(5, pull(1, owner)), []sites.ItemList{list(owner, 1, "", pull(1, owner, renamed))}, nil, nil},
		"unknown replaces nothing":      {held(0, pull(1, owner)), []sites.ItemList{list(owner, 1, "", pull(1, owner, unknown))}, nil, nil},
		"unknown of a new commit does":  {held(0, pull(1, owner)), []sites.ItemList{list(owner, 1, "", pull(1, owner, pushed, unknown))}, []wrote{{1, owner, "t", forge.VerdictUnknown}}, nil},
		"a list that names no commit":   {held(0, pull(1, owner)), []sites.ItemList{list(owner, 1, "", pull(1, owner, unknown, func(i *forge.Item) { i.Head = "" }))}, nil, nil},
		"gone from a whole list":        {held(0, pull(1, owner), pull(2, owner)), []sites.ItemList{list(owner, 1, "", pull(1, owner))}, nil, []int{2}},
		"gone from a list that was cut": {held(0, pull(1, owner)), []sites.ItemList{list(owner, 1, "timeout")}, nil, nil},
		"found again":                   {lost(held(0, pull(1, owner))), []sites.ItemList{list(owner, 1, "", pull(1, owner))}, []wrote{{1, owner, "t", forge.VerdictPassing}}, nil},
		"its list was not read":         {held(0, pull(1, owner)), []sites.ItemList{list(opened, 1, "")}, nil, nil},
		"another owner's list":          {held(0, pull(1, owner, func(i *forge.Item) { i.Owner = "org" })), []sites.ItemList{list(owner, 1, "")}, nil, nil},
		"another kind's list":           {held(0, pull(1, owner)), []sites.ItemList{func() sites.ItemList { l := list(owner, 1, ""); l.Kind = forge.KindIssue; return l }()}, nil, nil},
		"I gave my review, and it stays the owner's": {
			held(0, pull(1, forge.Why{Owner: true, Review: true})),
			[]sites.ItemList{list(owner, 1, "", pull(1, owner)), list(review, 1, "")},
			[]wrote{{1, owner, "t", forge.VerdictPassing}},
			nil,
		},
		"my review's list was cut": {
			held(0, pull(1, forge.Why{Owner: true, Review: true})),
			[]sites.ItemList{list(owner, 1, "", pull(1, owner)), list(review, 1, "timeout")},
			nil, nil,
		},
		"one of two lists was cut and none has it": {
			held(0, pull(1, forge.Why{Opened: true, Assigned: true})),
			[]sites.ItemList{list(opened, 1, ""), list(assigned, 1, "timeout")},
			nil, nil,
		},
		"two lists hold it": {
			nil,
			[]sites.ItemList{list(opened, 2, "", pull(1, opened)), list(owner, 1, "", pull(1, owner, renamed))},
			[]wrote{{1, forge.Why{Owner: true, Opened: true}, "t", forge.VerdictPassing}},
			nil,
		},
		"the repository's list tells the checks": {nil, []sites.ItemList{
			list(owner, 1, "", pull(1, owner, unknown, func(i *forge.Item) { i.Head = "" })),
			func() sites.ItemList { l := list(owner, 2, "", pull(1, owner)); l.Repo = "app"; return l }(),
		}, []wrote{{1, owner, "t", forge.VerdictPassing}}, nil},
		"another repository's list": {held(0, pull(1, owner)), []sites.ItemList{func() sites.ItemList { l := list(owner, 1, ""); l.Repo = "other"; return l }()}, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := poll.Compare(tc.known, tc.lists, func(*forge.Item) bool { return true })
			var write []wrote
			for _, h := range got.Write {
				write = append(write, wrote{h.Item.Number, h.Item.Why, h.Item.Title, h.Item.Checks})
			}
			if !slices.Equal(write, tc.write) {
				t.Errorf("writes %+v, want %+v", write, tc.write)
			}
			var ask []int
			for _, k := range got.Ask {
				ask = append(ask, k.Number)
			}
			if !slices.Equal(ask, tc.ask) {
				t.Errorf("asks for %v, want %v", ask, tc.ask)
			}
		})
	}
}
