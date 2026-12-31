package view

import (
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// TestWhatAQueryTakes holds each condition to a row it takes and one it leaves.
func TestWhatAQueryTakes(t *testing.T) {
	seen := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	row := func(change func(*keep.Need)) *Need {
		k := &keep.Need{Kind: "pull_request", Repo: "Group/sub/App", Title: "Fix the Ünï code", Up: seen.Add(time.Hour), Reason: needs.ChecksFailing, Item: forge.Address{Number: 7}}
		if change != nil {
			change(k)
		}
		n := need(k, seen)
		return &n
	}
	for name, tc := range map[string]struct {
		q      NeedQuery
		change func(*keep.Need)
		want   bool
	}{
		"no wish":                      {want: true},
		"its reason":                   {q: NeedQuery{Reason: Reasons{"idle", "pr_checks_failing"}}, want: true},
		"another reason":               {q: NeedQuery{Reason: Reasons{"idle"}}},
		"its band":                     {q: NeedQuery{Band: Bands{"decide"}}, want: true},
		"another band":                 {q: NeedQuery{Band: Bands{"broken", "stale"}}},
		"its kind":                     {q: NeedQuery{Kind: Kinds{"pull_request"}}, want: true},
		"another kind":                 {q: NeedQuery{Kind: Kinds{"finding"}}},
		"its owner":                    {q: NeedQuery{Of: Of{Owner: "group"}}, want: true},
		"a group below":                {q: NeedQuery{Of: Of{Owner: "group/SUB"}}, want: true},
		"the beginning of an owner":    {q: NeedQuery{Of: Of{Owner: "gro"}}},
		"its repository":               {q: NeedQuery{Of: Of{Repository: "group/sub/app"}}, want: true},
		"another repository":           {q: NeedQuery{Of: Of{Repository: "group/sub"}}},
		"words in the title":           {q: NeedQuery{Of: Of{Q: " CODE fix "}}, want: true},
		"words in title and path":      {q: NeedQuery{Of: Of{Q: "code app"}}, want: true},
		"a word that is nowhere":       {q: NeedQuery{Of: Of{Q: "code nowhere"}}},
		"new":                          {q: NeedQuery{New: true}, want: true},
		"seen before":                  {q: NeedQuery{New: true}, change: func(k *keep.Need) { k.Up = seen }},
		"there before the app looked":  {q: NeedQuery{New: true}, change: func(k *keep.Need) { k.Up = time.Time{} }},
		"muted":                        {change: func(k *keep.Need) { k.MutedAt = seen }},
		"muted, where that is asked":   {q: NeedQuery{Muted: true}, change: func(k *keep.Need) { k.MutedAt = seen }, want: true},
		"not muted, where that is not": {q: NeedQuery{Muted: true}},
	} {
		if got := tc.q.takes(row(tc.change)); got != tc.want {
			t.Errorf("%s: taken %v, want %v", name, got, tc.want)
		}
	}
}

// TestHowManyThingsWait holds two reasons of one thing together, and things that
// look alike apart.
func TestHowManyThingsWait(t *testing.T) {
	row := func(change func(*keep.Need)) string {
		n := &keep.Need{Kind: "finding", Site: 1, RepoID: 11, Title: "the same title"}
		change(n)
		return thing(n)
	}
	apart := []string{
		row(func(n *keep.Need) { n.Finding = "code 1" }), row(func(n *keep.Need) { n.Finding = "code 2" }), row(func(n *keep.Need) { n.Finding, n.RepoID = "code 1", 12 }),
		row(func(n *keep.Need) { n.Kind, n.Workflow, n.Branch = "workflow", "ci", "main" }), row(func(n *keep.Need) { n.Kind, n.Workflow, n.Branch = "workflow", "ci", "v1" }),
		row(func(n *keep.Need) { n.Kind, n.Item.Number = "issue", 1 }), row(func(n *keep.Need) { n.Kind, n.Item.Number = "pull_request", 1 }), row(func(n *keep.Need) { n.Kind, n.Item.Number, n.Site = "issue", 1, 2 }),
	}
	for i, a := range apart {
		for j, b := range apart {
			if (a == b) != (i == j) {
				t.Errorf("things %d and %d are one: %v", i, j, a == b)
			}
		}
	}
	if row(func(n *keep.Need) { n.Finding, n.Reason = "code 1", needs.FindingSevere }) != apart[0] {
		t.Error("two reasons of one thing are two things")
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

// TestWhatAnOpenPageHears has something go wrong, and somebody look at the list, which
// is nobody else's business.
func TestWhatAnOpenPageHears(t *testing.T) {
	var wrong func()
	ended := false
	v := &View{Store: keep.New(storetest.DB(t, keep.Parts()...)), OnWrong: func(changed func()) func() { wrong = changed; return func() { ended = true } }}
	heard := map[string]bool{}
	stop := v.watch(func(list string, _ ...string) { heard[list] = true })
	wrong()
	if !heard[listWrong] || !slices.Contains(shows["status.get"], listWrong) {
		t.Errorf("heard %v, want what is wrong among it", heard)
	}
	clear(heard)
	if err := v.Store.See(t.Context(), 1, time.Now()); err != nil || len(heard) > 0 {
		t.Errorf("after somebody has looked everybody hears %v, %v", heard, err)
	}
	if stop(); !ended {
		t.Error("it is never over")
	}
}
