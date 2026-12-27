package needs_test

import (
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
)

var now = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) time.Time { return now.Add(-d) }

const day = 24 * time.Hour

func TestItem(t *testing.T) {
	rules := needs.Rules{Now: now, IdleAfter: 30 * day, PersonKnown: true, CanMerge: map[int64]forge.Known{1: forge.Yes, 2: forge.No}}
	mine := forge.Item{
		Kind: forge.KindPullRequest, RepoID: 1, Updated: ago(time.Hour), Checks: forge.VerdictPassing, Mergeable: forge.Yes,
		Queued: forge.No, Robot: forge.No, Why: forge.Why{Owner: true, Opened: true},
	}
	for name, tc := range map[string]struct {
		edit func(*forge.Item)
		want []needs.Reason
	}{
		"a request of mine that can be merged":      {func(*forge.Item) {}, []needs.Reason{needs.Ready}},
		"no checks at all":                          {func(i *forge.Item) { i.Checks = forge.VerdictNone }, []needs.Reason{needs.Ready}},
		"checks not read":                           {func(i *forge.Item) { i.Checks = forge.VerdictUnknown }, nil},
		"whether it can be merged is not known":     {func(i *forge.Item) { i.Mergeable = forge.NotKnown }, nil},
		"whether it stands in a queue is not known": {func(i *forge.Item) { i.Queued = forge.NotKnown }, nil},
		"a draft":                      {func(i *forge.Item) { i.Draft = true }, nil},
		"the token cannot merge there": {func(i *forge.Item) { i.RepoID = 2 }, nil},
		"nobody read whether the token can merge": {func(i *forge.Item) { i.RepoID = 3 }, nil},
		"checks fail":                  {func(i *forge.Item) { i.Checks = forge.VerdictFailing }, []needs.Reason{needs.ChecksFailing}},
		"somebody asks me for changes": {func(i *forge.Item) { i.ChangesRequested, i.Mergeable = forge.Yes, forge.No }, []needs.Reason{needs.ChangesRequested}},
		"I asked somebody else for changes": {func(i *forge.Item) {
			i.ChangesRequested, i.Mergeable, i.Why.Opened = forge.Yes, forge.No, false
		}, []needs.Reason{needs.FromSomeoneElse}},
		"my review elsewhere, 40 days old": {func(i *forge.Item) {
			i.Why, i.RepoID, i.Updated = forge.Why{Review: true}, 9, ago(40*day)
		}, []needs.Reason{needs.ReviewRequested, needs.Idle}},
		"a robot's old request that can be merged": {func(i *forge.Item) {
			i.Why, i.Robot, i.Updated = forge.Why{Owner: true}, forge.Yes, ago(90*day)
		}, []needs.Reason{needs.Ready}},
		"an issue of somebody else": {func(i *forge.Item) {
			*i = forge.Item{Kind: forge.KindIssue, RepoID: 1, Updated: ago(day), Why: forge.Why{Owner: true}}
		}, []needs.Reason{needs.FromSomeoneElse}},
		"an issue assigned to me": {func(i *forge.Item) {
			*i = forge.Item{Kind: forge.KindIssue, RepoID: 1, Updated: ago(day), Why: forge.Why{Assigned: true}}
		}, []needs.Reason{needs.Assigned}},
		"my old issue in somebody else's project": {func(i *forge.Item) {
			*i = forge.Item{Kind: forge.KindIssue, RepoID: 9, Updated: ago(90 * day), Why: forge.Why{Opened: true}}
		}, nil},
		"idle since exactly 30 days":  {func(i *forge.Item) { i.Checks, i.Updated = forge.VerdictPending, ago(30*day) }, []needs.Reason{needs.Idle}},
		"an update time nobody told":  {func(i *forge.Item) { i.Checks, i.Updated = forge.VerdictPending, time.Time{} }, nil},
		"nothing keeps it any longer": {func(i *forge.Item) { i.Why, i.Checks = forge.Why{}, forge.VerdictFailing }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			it := mine
			tc.edit(&it)
			if got := needs.Item(&it, &rules); !slices.Equal(got, tc.want) {
				t.Errorf("Item = %v, want %v", got, tc.want)
			}
		})
	}
	t.Run("a site connected only by a robot tells nobody apart", func(t *testing.T) {
		robots := rules
		robots.PersonKnown = false
		it := forge.Item{Kind: forge.KindIssue, RepoID: 1, Updated: ago(day), Why: forge.Why{Owner: true}}
		if got := needs.Item(&it, &robots); got != nil {
			t.Errorf("Item = %v, want nothing", got)
		}
	})
}

// run is run id of workflow ci on branch main, created and started at.
func run(id int64, at time.Time, v forge.Verdict) forge.Run {
	return forge.Run{RepoID: 1, ID: id, Workflow: "ci.yaml", Branch: "main", Trigger: forge.TriggerOther, Created: at, Started: at, Verdict: v}
}

func on(r forge.Run, branch string) forge.Run { r.Branch = branch; return r }

func by(r forge.Run, trigger forge.Trigger) forge.Run { r.Trigger = trigger; return r }

func again(r forge.Run, at time.Time, v forge.Verdict) forge.Run {
	r.Started, r.Verdict = at, v
	return r
}

func TestJudge(t *testing.T) {
	const fail, pass, cancelled, skipped, pending = forge.VerdictFailing, forge.VerdictPassing, forge.VerdictCancelled, forge.VerdictSkipped, forge.VerdictPending
	failed := run(2, ago(5*day), fail)
	type want struct {
		branch      string
		first, last int64
		release     bool
		repeating   bool
	}
	for name, tc := range map[string]struct {
		runs []forge.Run
		want []want
	}{
		"passed":                                         {[]forge.Run{run(1, ago(day), pass)}, nil},
		"failed twice after a pass":                      {[]forge.Run{run(3, ago(time.Hour), fail), run(1, ago(9*day), pass), failed}, []want{{"main", 2, 3, false, false}}},
		"passed since":                                   {[]forge.Run{failed, run(3, ago(day), pass)}, nil},
		"cancelled since":                                {[]forge.Run{failed, run(3, ago(day), cancelled)}, []want{{"main", 2, 2, false, false}}},
		"skipped since":                                  {[]forge.Run{failed, run(3, ago(day), skipped)}, []want{{"main", 2, 2, false, false}}},
		"a newer run is under way":                       {[]forge.Run{failed, run(3, ago(time.Minute), pending)}, []want{{"main", 2, 2, false, false}}},
		"failed 63 days ago":                             {[]forge.Run{run(1, ago(63*day), fail)}, nil},
		"failed 62 days ago":                             {[]forge.Run{run(1, ago(62*day), fail)}, []want{{"main", 1, 1, false, false}}},
		"started again and passed":                       {[]forge.Run{failed, again(failed, ago(time.Hour), pass)}, nil},
		"started again, not ended":                       {[]forge.Run{failed, again(failed, ago(time.Minute), pending)}, []want{{"main", 2, 2, false, true}}},
		"only the older one repaired":                    {[]forge.Run{run(1, ago(6*day), fail), failed, again(run(1, ago(6*day), fail), ago(time.Hour), pass)}, nil},
		"an old pass started again and failed":           {[]forge.Run{run(1, ago(6*day), pass), run(2, ago(5*day), pass), again(run(1, ago(6*day), pass), ago(time.Hour), fail)}, []want{{"main", 1, 1, false, false}}},
		"a stranger's request from a branch called main": {[]forge.Run{run(1, ago(day), pass), by(run(2, ago(time.Hour), fail), forge.TriggerPullRequest)}, nil},
		"a merge queue's try":                            {[]forge.Run{by(run(2, ago(time.Hour), fail), forge.TriggerMergeQueue)}, nil},
		"a branch that does not count":                   {[]forge.Run{on(failed, "try/it")}, nil},
		"a branch the person named":                      {[]forge.Run{on(failed, "stable")}, []want{{"stable", 2, 2, false, false}}},
		"a release":                                      {[]forge.Run{on(failed, "v1.2.3")}, []want{{"v1.2.3", 2, 2, true, false}}},
		"a test release":                                 {[]forge.Run{on(failed, "v1.2.3-dev.4")}, []want{{"v1.2.3-dev.4", 2, 2, true, false}}},
		"a request that calls itself a release":          {[]forge.Run{by(on(failed, "v1.2.3"), forge.TriggerPullRequest)}, nil},
		"a newer release passed":                         {[]forge.Run{on(failed, "v1.2.3"), on(run(3, ago(day), pass), "v1.2.4")}, nil},
		"an older release passed":                        {[]forge.Run{on(failed, "v1.2.3"), on(run(1, ago(6*day), pass), "v1.2.2")}, []want{{"v1.2.3", 2, 2, true, false}}},
		"a passing branch does not repair a release":     {[]forge.Run{on(failed, "v1.2.3"), run(3, ago(day), pass)}, []want{{"v1.2.3", 2, 2, true, false}}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []want
			for _, f := range needs.Judge(tc.runs, map[int64][]string{1: {"main", "stable"}}, nil, now) {
				got = append(got, want{f.Last.Branch, f.First, f.Last.ID, f.Release, f.Repeating})
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("Judge = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestJudgeKeepsLinesApart(t *testing.T) {
	other := run(4, ago(time.Hour), forge.VerdictPassing)
	other.Workflow = "docs.yaml"
	elsewhere := run(5, ago(time.Hour), forge.VerdictPassing)
	elsewhere.RepoID = 2
	got := needs.Judge([]forge.Run{run(1, ago(day), forge.VerdictFailing), other, elsewhere}, map[int64][]string{1: {"main"}, 2: {"main"}}, nil, now)
	if len(got) != 1 || got[0].Last.ID != 1 {
		t.Errorf("Judge = %+v, want run 1's failure: another workflow and another repository passed", got)
	}
}

func TestJudgeForgetsAWorkflowThatIsGone(t *testing.T) {
	failed := run(1, ago(day), forge.VerdictFailing)
	for name, tc := range map[string]struct {
		defined map[int64]needs.Defined
		want    int
	}{
		"it is there":                       {map[int64]needs.Defined{1: {Asked: now, Paths: map[string]bool{"ci.yaml": true}}}, 1},
		"it is gone":                        {map[int64]needs.Defined{1: {Asked: now, Paths: map[string]bool{"other.yaml": true}}}, 0},
		"the last one is gone":              {map[int64]needs.Defined{1: {Asked: now}}, 0},
		"the list was asked before it ran":  {map[int64]needs.Defined{1: {Asked: ago(2 * day)}}, 1},
		"nobody read the repository's list": {map[int64]needs.Defined{2: {Asked: now}}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			if got := needs.Judge([]forge.Run{failed}, map[int64][]string{1: {"main"}}, tc.defined, now); len(got) != tc.want {
				t.Errorf("Judge = %+v, want %d failing", got, tc.want)
			}
		})
	}
}
