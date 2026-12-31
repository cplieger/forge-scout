package view

import (
	"context"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire/needsapi"
)

// TestWhatAQueryTakes holds each condition to a row it takes and one it leaves.
func TestWhatAQueryTakes(t *testing.T) {
	seen := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	row := func(change func(*Need)) *Need {
		k := keep.Need{Kind: "pull_request", Repo: "Group/sub/App", Title: "Fix the Ünï code", Reason: needs.ChecksFailing, Item: forge.Address{Number: 7}}
		n := need(&waits{k, needsapi.Need[NeedCode]{Code: "pr_checks_failing", Level: needsapi.Decide, New: true}})
		if change != nil {
			change(&n)
		}
		return &n
	}
	for name, tc := range map[string]struct {
		q      NeedQuery
		change func(*Need)
		but    string
		want   bool
	}{
		"no wish":                       {want: true},
		"its code":                      {q: NeedQuery{Code: NeedCodes{"idle", "pr_checks_failing"}}, want: true},
		"another code":                  {q: NeedQuery{Code: NeedCodes{"idle"}}},
		"its level":                     {q: NeedQuery{Level: Levels{"decide"}}, want: true},
		"another level":                 {q: NeedQuery{Level: Levels{"broken", "stale"}}},
		"its subject":                   {q: NeedQuery{Subject: Subjects{"pull_request"}}, want: true},
		"another subject":               {q: NeedQuery{Subject: Subjects{"finding"}}},
		"another code, to count them":   {q: NeedQuery{Code: NeedCodes{"idle"}}, but: fieldCode, want: true},
		"another level, to count codes": {q: NeedQuery{Level: Levels{"stale"}}, but: fieldCode},
		"its owner":                     {q: NeedQuery{Of: Of{Owner: "group"}}, want: true},
		"a group below":                 {q: NeedQuery{Of: Of{Owner: "group/SUB"}}, want: true},
		"the beginning of an owner":     {q: NeedQuery{Of: Of{Owner: "gro"}}},
		"its repository":                {q: NeedQuery{Of: Of{Repository: "group/sub/app"}}, want: true},
		"another repository":            {q: NeedQuery{Of: Of{Repository: "group/sub"}}},
		"words in the title":            {q: NeedQuery{Of: Of{Q: " CODE fix "}}, want: true},
		"words in title and path":       {q: NeedQuery{Of: Of{Q: "code app"}}, want: true},
		"a word that is nowhere":        {q: NeedQuery{Of: Of{Q: "code nowhere"}}},
		"new":                           {q: NeedQuery{New: true}, want: true},
		"seen before":                   {q: NeedQuery{New: true}, change: func(n *Need) { n.New = false }},
		"muted":                         {change: func(n *Need) { n.MutedAt = &seen }},
		"muted, where that is asked":    {q: NeedQuery{Muted: true}, change: func(n *Need) { n.MutedAt = &seen }, want: true},
		"not muted, where that is not":  {q: NeedQuery{Muted: true}},
	} {
		if got := tc.q.takes(row(tc.change), tc.but); got != tc.want {
			t.Errorf("%s: taken %v, want %v", name, got, tc.want)
		}
	}
}

// TestWhatOfALeftOutRepositoryIsNotShown asks for a workflow, a finding and an
// issue.
func TestWhatOfALeftOutRepositoryIsNotShown(t *testing.T) {
	v := &View{
		Unread: func(_ string, r *forge.Repo) bool { return r.Path == "me/quiet" },
		LeavesOut: func(_ string, it *forge.Item) int {
			if it.Kind == forge.KindIssue && it.Author == "her" && len(it.Labels) == 1 {
				return 1
			}
			return 0
		},
	}
	for name, tc := range map[string]struct {
		need keep.Need
		out  bool
	}{
		"a workflow there":     {keep.Need{Kind: "workflow", Repo: "me/quiet"}, true},
		"a finding there":      {keep.Need{Kind: "finding", Repo: "me/quiet"}, true},
		"a workflow elsewhere": {keep.Need{Kind: "workflow", Repo: "me/app"}, false},
		"an issue by a rule":   {keep.Need{Kind: "issue", Repo: "me/app", Author: "her", Labels: []string{"later"}, Item: forge.Address{Kind: forge.KindIssue, Number: 1}}, true},
		"another issue":        {keep.Need{Kind: "issue", Repo: "me/app", Author: "him", Labels: []string{"later"}, Item: forge.Address{Kind: forge.KindIssue, Number: 2}}, false},
	} {
		if out := v.leavesOut(&tc.need); out != tc.out {
			t.Errorf("%s: left out %v, want %v", name, out, tc.out)
		}
	}
}

// TestWhatAnOpenPageHears has something change that somebody waits for, and something else
// in between.
func TestWhatAnOpenPageHears(t *testing.T) {
	v, heard := kept(t, &View{}), make(chan string, 8)
	t.Cleanup(v.watch(func(list string, _ ...string) { heard <- list }))
	for _, change := range [][]string{{keep.ChangedPulls, ListNeeds}, {keep.ChangedHistory}, {keep.ChangedConnections, ListNeeds}} {
		if err := v.Store.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			_, err := tx.Changed(ctx, change[0])
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for _, want := range change {
			if got := <-heard; got != want {
				t.Errorf("after a change of %s an open page hears of %s, want %s", change[0], got, want)
			}
		}
	}
}
