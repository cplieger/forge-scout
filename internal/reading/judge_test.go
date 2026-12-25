package reading

import (
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
)

var start = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func hour(n int) time.Time { return start.Add(time.Duration(n) * time.Hour) }

func ended(id int64, at int, how forgeapi.CheckState) forgeapi.Run {
	return forgeapi.Run{
		Ref: forgeapi.RunRef{ID: id}, Name: "ci", WorkflowPath: "ci.yaml", Branch: "main", CreatedAt: hour(at),
		State: forgeapi.RunCompleted, Conclusion: how, Trigger: forgeapi.TriggerPush,
	}
}

func TestJudge(t *testing.T) {
	const pass, fail = forgeapi.CheckPassing, forgeapi.CheckFailing
	failing := func(run int64, at, since, count int, atLeast bool) *store.Verdict {
		return &store.Verdict{Run: run, Created: hour(at), Failing: true, Now: store.Failures{Since: hour(since), Count: count, AtLeast: atLeast}}
	}
	good := &store.Verdict{Run: 1, Created: hour(1)}
	for name, c := range map[string]struct {
		before  *store.Verdict
		runs    []forgeapi.Run
		since   int
		unseen  bool // something may lie between before and since
		run     int64
		failing bool
		now     store.Failures
	}{
		"the first run ever seen fails":        {runs: []forgeapi.Run{ended(1, 1, fail)}, run: 1, failing: true, now: store.Failures{Since: hour(1), Count: 1, AtLeast: true}},
		"it fails after a good one":            {runs: []forgeapi.Run{ended(2, 2, fail), ended(1, 1, pass)}, run: 2, failing: true, now: store.Failures{Since: hour(2), Count: 1}},
		"one more failure":                     {before: failing(2, 2, 2, 1, false), runs: []forgeapi.Run{ended(3, 3, fail)}, run: 3, failing: true, now: store.Failures{Since: hour(2), Count: 2}},
		"it passes":                            {before: failing(2, 2, 2, 1, false), runs: []forgeapi.Run{ended(3, 3, pass)}, run: 3},
		"a cancelled run says nothing":         {before: failing(2, 2, 2, 1, false), runs: []forgeapi.Run{ended(3, 3, forgeapi.CheckCancelled)}, run: 2, failing: true, now: store.Failures{Since: hour(2), Count: 1}},
		"a skipped run says nothing":           {before: failing(2, 2, 2, 1, false), runs: []forgeapi.Run{ended(3, 3, forgeapi.CheckSkipped)}, run: 2, failing: true, now: store.Failures{Since: hour(2), Count: 1}},
		"an older run changes nothing":         {before: failing(2, 2, 2, 1, false), runs: []forgeapi.Run{ended(1, 1, pass)}, run: 2, failing: true, now: store.Failures{Since: hour(2), Count: 1}},
		"the same run read again":              {before: failing(2, 2, 2, 1, false), runs: []forgeapi.Run{ended(2, 2, fail)}, run: 2, failing: true, now: store.Failures{Since: hour(2), Count: 1}},
		"runs may be missing in between":       {before: good, since: 5, unseen: true, runs: []forgeapi.Run{ended(6, 6, fail)}, run: 6, failing: true, now: store.Failures{Since: hour(6), Count: 1, AtLeast: true}},
		"the list reaches back to the last":    {before: good, since: 1, unseen: true, runs: []forgeapi.Run{ended(1, 1, pass), ended(6, 6, fail)}, run: 6, failing: true, now: store.Failures{Since: hour(6), Count: 1}},
		"two runs of one moment, by their ids": {runs: []forgeapi.Run{ended(4, 1, fail), ended(3, 1, pass)}, run: 4, failing: true, now: store.Failures{Since: hour(1), Count: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			said := judge(map[string]*store.Verdict{"ci.yaml": c.before}, c.runs, "main", hour(c.since), !c.unseen)
			got := said.verdicts["ci.yaml"]
			if got == nil {
				got = c.before
			}
			if got.Run != c.run || got.Failing != c.failing || got.Now != c.now {
				t.Errorf("the verdict = %+v, want run %d, failing %t, %+v", *got, c.run, c.failing, c.now)
			}
		})
	}
}

// TestTheSameRunStartedAgain holds that a run which fails, passes and fails
// again counts once, and that what was before it stays known.
func TestTheSameRunStartedAgain(t *testing.T) {
	var v *store.Verdict
	for _, how := range []forgeapi.CheckState{forgeapi.CheckFailing, forgeapi.CheckPassing, forgeapi.CheckFailing} {
		runs := []forgeapi.Run{ended(1, 1, forgeapi.CheckFailing), ended(2, 2, how)}
		if next := judge(map[string]*store.Verdict{"ci.yaml": v}, runs, "main", hour(0), true).verdicts["ci.yaml"]; next != nil {
			v = next
		}
	}
	if want := (store.Failures{Since: hour(1), Count: 2, AtLeast: true}); !v.Failing || v.Now != want {
		t.Errorf("the verdict = %+v, want %+v", *v, want)
	}
}

func TestLookFrom(t *testing.T) {
	now := time.Date(2026, 3, 20, 15, 0, 0, 0, time.UTC)
	days := func(n int) time.Time { return now.AddDate(0, 0, -n) }
	midnight := func(n int) time.Time { return days(n).Truncate(24 * time.Hour) }
	failed := func(n int) map[string]*store.Verdict {
		return map[string]*store.Verdict{"a": {Created: days(n), Failing: true}, "b": {Created: days(30)}, "c": nil}
	}
	for name, c := range map[string]struct {
		repo  store.Repository
		flows map[string]*store.Verdict
		want  time.Time
	}{
		"the first time":              {want: midnight(35)},
		"as usual":                    {repo: store.Repository{RunsRead: days(0)}, want: midnight(2)},
		"after a week away":           {repo: store.Repository{RunsRead: days(7)}, want: midnight(7)},
		"one was not finished":        {repo: store.Repository{RunsRead: days(0), RunsPending: days(5)}, want: midnight(5)},
		"one fails since ten days":    {repo: store.Repository{RunsRead: days(0)}, flows: failed(10), want: midnight(10)},
		"nothing older than the most": {repo: store.Repository{RunsRead: days(0)}, flows: failed(90), want: midnight(35)},
	} {
		if got := lookFrom(now, &c.repo, c.flows); !got.Equal(c.want) {
			t.Errorf("%s: from %v, want %v", name, got, c.want)
		}
	}
}
