package view

import (
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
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
