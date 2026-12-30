package view

import (
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
)

func item(change func(*keep.ListedItem)) *Item {
	v := &keep.ListedItem{Web: "https://git.example", Site: 2, Reasons: []string{"idle", "assigned"}, RepoID: 11, Number: 7, Title: "Fix it", Author: "Her", Labels: []string{"Bug", "ui"}}
	v.At.Repo = "me/app"
	if change != nil {
		change(v)
	}
	return new(itemRow(v))
}

func TestWhatAnItemQueryTakes(t *testing.T) {
	for name, tc := range map[string]struct {
		q    ItemQuery
		want bool
	}{
		"no wish":                {want: true},
		"its author":             {q: ItemQuery{Author: "her"}, want: true},
		"another author":         {q: ItemQuery{Author: "he"}},
		"both labels":            {q: ItemQuery{Label: Texts{"UI", "bug"}}, want: true},
		"a label it lacks":       {q: ItemQuery{Label: Texts{"ui", "docs"}}},
		"one of its reasons":     {q: ItemQuery{Reason: Reasons{"pr_ready", "assigned"}}, want: true},
		"a reason it lacks":      {q: ItemQuery{Reason: Reasons{"pr_ready"}}},
		"a word of the title":    {q: ItemQuery{Of: Of{Q: "FIX"}}, want: true},
		"a word with an accent":  {q: ItemQuery{Of: Of{Q: "fíx"}}, want: true},
		"another repository":     {q: ItemQuery{Of: Of{Repository: "me/other"}}},
		"its owner, by its path": {q: ItemQuery{Of: Of{Owner: "ME"}}, want: true},
	} {
		if got := tc.q.takes(item(nil)); got != tc.want {
			t.Errorf("%s: taken %v, want %v", name, got, tc.want)
		}
	}
}

func TestWhichRuleLeavesAnItemOut(t *testing.T) {
	for _, rule := range []int{0, 2} {
		v := &View{LeavesOut: func(string, *forge.Item) int { return rule }}
		if r := v.itemRow(&keep.ListedItem{}); r.LeftOut != (rule != 0) || r.LeftOutBy != Number(rule) {
			t.Errorf("by rule %d: left out %v by %d", rule, r.LeftOut, r.LeftOutBy)
		}
	}
}

func TestTheIDOfAnItem(t *testing.T) {
	if id := item(nil).ID; id != "2.11.7" {
		t.Errorf("the id = %s, want site, repository and number", id)
	}
	if id := item(func(v *keep.ListedItem) { v.RepoID, v.RepoRef = 0, "v1.abc" }).ID; id != "2.v1.abc.7" {
		t.Errorf("the id without the repository's number = %s", id)
	}
}

func TestTheOrdersOfItems(t *testing.T) {
	at := func(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }
	all := []*Item{
		item(func(v *keep.ListedItem) {
			v.Number, v.Title, v.At.Repo, v.Updated, v.Created = 1, "b", "x/1", at(3), at(1)
		}),
		item(func(v *keep.ListedItem) {
			v.Number, v.Title, v.At.Repo, v.Updated, v.Created = 2, "A", "x/3", at(5), at(2)
		}),
		item(func(v *keep.ListedItem) { v.Number, v.Title, v.At.Repo = 3, "c", "x/2" }),
	}
	for sort, want := range map[Sort][]Number{
		"": {2, 1, 3}, "-updated": {2, 1, 3}, "updated": {3, 1, 2}, "-created": {2, 1, 3}, "created": {3, 1, 2},
		"title": {2, 1, 3}, "-title": {3, 1, 2}, "repository": {1, 3, 2}, "-repository": {2, 3, 1},
	} {
		q := ItemQuery{Sort: sort}
		got := slices.Clone(all)
		slices.SortFunc(got, q.before)
		for i := range got {
			if got[i].Number != want[i] {
				t.Errorf("sort=%s: %d, %d, %d, want %v", sort, got[0].Number, got[1].Number, got[2].Number, want)
				break
			}
		}
	}
	for _, s := range Sort("").Values() {
		if (&ItemQuery{Sort: Sort(s)}).before(all[0], all[1]) == 0 {
			t.Errorf("sort=%s orders nothing", s)
		}
	}
}

func TestEveryStoredWordHasOneOnTheWire(t *testing.T) {
	for _, k := range []forge.Known{forge.Yes, forge.No, forge.NotKnown} {
		if !slices.Contains(Known("").Values(), string(KnownOf(k))) {
			t.Errorf("%v has no word", k)
		}
	}
	for _, v := range []forge.Verdict{forge.VerdictUnknown, forge.VerdictPassing, forge.VerdictFailing, forge.VerdictPending, forge.VerdictNone, forge.VerdictNeutral, forge.VerdictCancelled, forge.VerdictSkipped, forge.VerdictUnreadable} {
		if !slices.Contains(Result("").Values(), string(ResultOf(v))) {
			t.Errorf("%q has no word", v)
		}
	}
}

func TestWhatTheOtherQueriesTake(t *testing.T) {
	yes, no := true, false
	run, finding := &Run{Repository: "me/app", Name: "CI", Workflow: "ci.yaml", Branch: "main", Result: "passing", Repaired: true}, &Finding{Repository: "me/app", Tool: "CodeQL", Severity: "high"}
	for name, tc := range map[string]struct{ got, want bool }{
		"a run that was repaired":       {(&RunQuery{Repaired: &yes}).takes(run), true},
		"one that never was":            {(&RunQuery{Repaired: &no}).takes(run), false},
		"a run of its workflow":         {(&RunQuery{Workflow: "ci.yaml", Branch: "main", Result: Results{"passing"}}).takes(run), true},
		"a run of another workflow":     {(&RunQuery{Workflow: "release.yaml"}).takes(run), false},
		"a run on another branch":       {(&RunQuery{Branch: "next"}).takes(run), false},
		"a finding of its tool":         {(&FindingQuery{Tool: "CodeQL", Severity: Severities{"high"}}).takes(finding), true},
		"a finding of another tool":     {(&FindingQuery{Tool: "zizmor"}).takes(finding), false},
		"a finding of another severity": {(&FindingQuery{Severity: Severities{"low"}}).takes(finding), false},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: taken %v, want %v", name, tc.got, tc.want)
		}
	}
}
