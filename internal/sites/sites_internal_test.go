package sites

import (
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forgeapi/v3"
)

// A state told in no word we know is no end: the list is cut instead.
func TestAnItemOfNoKnownStateIsNoEnd(t *testing.T) {
	row := func(n int, open, ended bool) told {
		return told{Kind: forge.KindIssue, RepoRef: "app", Number: n, open: open, ended: ended}
	}
	l := ItemList{Kind: forge.KindIssue}
	l.take(List[told]{Of: "me", Rows: []told{row(1, true, false), row(2, false, true), row(3, false, false)}})
	if len(l.Rows) != 1 || l.Rows[0].Number != 1 || len(l.Ended) != 1 || l.Ended[0].Number != 2 || l.Cut != "state_unknown" {
		t.Errorf("take = open %v, ended %v, cut %q, want 1, 2 and the state named", l.Rows, l.Ended, l.Cut)
	}
}

// TestARobotNeverHasTheLastWord has a person answer, then a robot of the site and
// one that only the settings name.
func TestARobotNeverHasTheLastWord(t *testing.T) {
	words := []forgeapi.Word{{Author: "Tidy"}, {Author: "ci", AuthorKind: forgeapi.AccountKindBot}, {Author: "her"}, {Author: "me"}}
	for want, r := range map[string]*Reader{"Tidy": {}, "her": {Robot: func(login string) bool { return login == "Tidy" }}} {
		if w := r.lastWord(words, false); w == nil || w.By != want {
			t.Errorf("the last word = %+v, want %s's", w, want)
		}
	}
}

// TestHowLongARunTook takes what each site tells of it.
func TestHowLongARunTook(t *testing.T) {
	at := func(minute int) time.Time { return time.Date(2026, 12, 30, 8, minute, 0, 0, time.UTC) }
	for name, tc := range map[string]struct {
		run  forgeapi.Run
		want time.Duration
	}{
		"GitHub, by its last change":   {forgeapi.Run{State: forgeapi.RunCompleted, StartedAt: at(1), UpdatedAt: at(5)}, 4 * time.Minute},
		"Gitea, by its end":            {forgeapi.Run{State: forgeapi.RunCompleted, StartedAt: at(1), FinishedAt: at(3), UpdatedAt: at(50)}, 2 * time.Minute},
		"a site that says it":          {forgeapi.Run{State: forgeapi.RunCompleted, StartedAt: at(1), FinishedAt: at(3), Duration: time.Second}, time.Second},
		"GitLab's list, with no start": {forgeapi.Run{State: forgeapi.RunCompleted, CreatedAt: at(1), UpdatedAt: at(5)}, 0},
		"a clock that went back":       {forgeapi.Run{State: forgeapi.RunCompleted, StartedAt: at(5), UpdatedAt: at(1)}, 0},
		"one that still runs":          {forgeapi.Run{State: forgeapi.RunInProgress, StartedAt: at(1), UpdatedAt: at(5)}, 0},
	} {
		if got := RunOf(&tc.run, 1).Took; got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// TestChecksThatTheTokenMayNotRead tells them from checks there are none of and from those
// that were not read.
func TestChecksThatTheTokenMayNotRead(t *testing.T) {
	for name, tc := range map[string]struct {
		state forgeapi.CheckState
		why   *forgeapi.Partial
		want  forge.Verdict
	}{
		"none":                       {want: forge.VerdictNone},
		"refused":                    {why: &forgeapi.Partial{Reason: forgeapi.PartialForbidden}, want: forge.VerdictUnreadable},
		"cut short":                  {why: &forgeapi.Partial{Reason: forgeapi.PartialPaginationCap}, want: forge.VerdictUnknown},
		"one failed, others refused": {state: forgeapi.CheckFailing, why: &forgeapi.Partial{Reason: forgeapi.PartialForbidden}, want: forge.VerdictFailing},
	} {
		if got := checksOf(&forgeapi.ActionState{Checks: tc.state}, tc.why); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
