package poll_test

import (
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/sites"
)

func TestSettle(t *testing.T) {
	both := forge.Why{Owner: true, Review: true}
	hidden := func() map[forge.Address]*forge.Held {
		known := lost(held(0, pull(1, owner)))
		for _, h := range known {
			h.Hidden = true
		}
		return known
	}
	for name, tc := range map[string]struct {
		known      map[forge.Address]*forge.Held
		fate       sites.Fate
		item       forge.Item
		asked      int
		leaves     bool
		overlooked bool
		// why is what keeps the written item, none where nothing is written.
		why    forge.Why
		lost   time.Time
		hidden bool
		moved  bool
	}{
		"open, its repository left the owner":       {known: held(0, pull(1, owner)), fate: sites.FateOpen, item: pull(1, forge.Why{}), asked: 1, moved: true, leaves: true},
		"closed":                                    {known: held(0, pull(1, owner)), fate: sites.FateClosed, asked: 1, leaves: true},
		"deleted":                                   {known: held(0, pull(1, owner)), fate: sites.FateGone, asked: 1, leaves: true},
		"open, and nothing keeps it for me":         {known: held(0, pull(1, review)), fate: sites.FateOpen, item: pull(1, forge.Why{}), asked: 1, leaves: true},
		"open, and still for me":                    {known: held(0, pull(1, review)), fate: sites.FateOpen, item: pull(1, review), asked: 1, overlooked: true},
		"open in an owner's repository":             {known: held(0, pull(1, owner)), fate: sites.FateOpen, item: pull(1, forge.Why{}), asked: 1, overlooked: true},
		"open, my review given":                     {known: held(0, pull(1, both)), fate: sites.FateOpen, item: pull(1, forge.Why{}), asked: 1, overlooked: true, why: owner},
		"open again after it was lost":              {known: lost(held(0, pull(1, owner))), fate: sites.FateOpen, item: pull(1, forge.Why{}), asked: 1, overlooked: true, why: owner},
		"its repository does not answer":            {known: held(0, pull(1, owner)), fate: sites.FateHidden, asked: 1, why: owner, lost: at(1), hidden: true},
		"no answer":                                 {known: held(0, pull(1, owner)), fate: sites.FateUnread, asked: 1, why: owner, lost: at(1)},
		"no answer again":                           {known: lost(held(0, pull(1, owner))), fate: sites.FateUnread, asked: 9},
		"no answer, and then the repository too":    {known: lost(held(0, pull(1, owner))), fate: sites.FateHidden, asked: 9, why: owner, lost: at(0), hidden: true},
		"still hidden":                              {known: hidden(), fate: sites.FateHidden, asked: 9},
		"closed, by an answer to an older question": {known: held(5, pull(1, owner)), fate: sites.FateClosed, asked: 1},
		"one nobody knows":                          {fate: sites.FateClosed, asked: 1},
	} {
		t.Run(name, func(t *testing.T) {
			ask := sites.ItemAsk{Kind: forge.KindPullRequest, Repo: forge.Repo{Ref: "app"}, Number: 1}
			got := poll.Settle(tc.known, []sites.Answer{{Ask: ask, Asked: at(tc.asked), Fate: tc.fate, Item: tc.item}}, func(*forge.Item) bool { return !tc.moved })
			if (len(got.Leave) == 1) != tc.leaves || (len(got.Overlooked) == 1) != tc.overlooked {
				t.Errorf("Settle = leaves %v, overlooked %v, want %v and %v", got.Leave, got.Overlooked, tc.leaves, tc.overlooked)
			}
			if tc.leaves && len(got.Leave) == 1 && got.Leave[0].Closed != (tc.fate == sites.FateClosed) {
				t.Errorf("it ended for every account: %v, want that of a closed one alone", got.Leave[0].Closed)
			}
			if (len(got.Write) == 1) == tc.why.None() {
				t.Fatalf("Settle writes %+v, want %+v", got.Write, tc.why)
			}
			if len(got.Write) == 0 {
				return
			}
			if h := got.Write[0]; h.Item.Why != tc.why || !h.Lost.Equal(tc.lost) || h.Hidden != tc.hidden || h.Item.Title != "t" {
				t.Errorf("Settle writes %+v, want it kept for %+v, lost %v, hidden %v", h, tc.why, tc.lost, tc.hidden)
			}
		})
	}
}
