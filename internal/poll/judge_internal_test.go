package poll

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
)

// TestWhatWaitsForWhom judges one item at a site where two people and everybody have an
// account, and one is nobody's any more.
func TestWhatWaitsForWhom(t *testing.T) {
	const ann, ben int64 = 501, 502
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	site := Site{Accounts: []Account{{Login: "Ann", Person: ann}, {Login: "ben", Person: ben}, {Login: "ben-too", Person: ben}, {Login: "robot", Shared: true}, {Login: "old"}}}
	pull := func(change func(it *forge.Item)) forge.Item {
		it := forge.Item{RepoRef: "r", RepoID: 1, Kind: forge.KindPullRequest, Number: 1, Author: "her", Updated: now, Checks: forge.VerdictPassing, Why: forge.Why{Owner: true}}
		change(&it)
		return it
	}
	said := func(by string) *forge.Word { return &forge.Word{By: by, At: now} }
	for name, tc := range map[string]struct {
		it     forge.Item
		theirs []keep.Theirs
		want   []string
	}{
		"both are asked, and nobody named the owner": {
			it:     pull(func(it *forge.Item) { it.Why = forge.Why{} }),
			theirs: []keep.Theirs{{Person: ann, Why: forge.Why{Review: true}}, {Person: ben, Why: forge.Why{Review: true, Assigned: true}}},
			want:   []string{"review_requested 501", "review_requested 502", "assigned 502"},
		},
		"what all see is there once": {
			it:     pull(func(it *forge.Item) { it.Checks, it.Updated = forge.VerdictFailing, now.AddDate(0, 0, -40) }),
			theirs: []keep.Theirs{{Person: ann, Why: forge.Why{Assigned: true}}},
			want:   []string{"pr_checks_failing 0", "assigned 501", "from_someone_else 0", "idle 0"},
		},
		"what only ann sees": {
			it:     pull(func(it *forge.Item) { it.Checks, it.Why, it.Author = forge.VerdictFailing, forge.Why{}, "ann" }),
			theirs: []keep.Theirs{{Person: ann, Why: forge.Why{Opened: true}}},
			want:   []string{"pr_checks_failing 501"},
		},
		"a colleague had the last word": {
			it:     pull(func(it *forge.Item) { it.Why, it.LastWord = forge.Why{}, said("ann") }),
			theirs: []keep.Theirs{{Person: ann, Why: forge.Why{Assigned: true}}, {Person: ben, Why: forge.Why{Opened: true}}},
			want:   []string{"assigned 501", "answered 502"},
		},
		"my other account had it": {
			it:     pull(func(it *forge.Item) { it.Why, it.LastWord = forge.Why{}, said("BEN-too") }),
			theirs: []keep.Theirs{{Person: ben, Why: forge.Why{Opened: true}}},
		},
		"everybody's account had it": {
			it:     pull(func(it *forge.Item) { it.Why, it.LastWord = forge.Why{}, said("robot") }),
			theirs: []keep.Theirs{{Person: ben, Why: forge.Why{Opened: true}}},
		},
		"everybody's account is assigned, and ben too": {
			it:     pull(func(it *forge.Item) { it.Why = forge.Why{Assigned: true} }),
			theirs: []keep.Theirs{{Person: ben, Why: forge.Why{Assigned: true}}},
			want:   []string{"assigned 0"},
		},
		"an account of nobody opened it": {it: pull(func(it *forge.Item) { it.Author = "old" }), want: []string{"from_someone_else 0"}},
		"everybody's account opened it":  {it: pull(func(it *forge.Item) { it.Author = "robot" })},
	} {
		t.Run(name, func(t *testing.T) {
			for i := range tc.theirs {
				tc.theirs[i].Address = tc.it.Address()
			}
			rules := needs.Rules{Now: now, IdleAfter: idleAfter, People: true}
			var got []string
			for _, w := range site.forEach(&keep.Stand{Items: []forge.Item{tc.it}, Theirs: tc.theirs}, &rules) {
				got = append(got, fmt.Sprint(w.Reason, " ", w.Person))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("waits %q, want %q", got, tc.want)
			}
		})
	}
}
