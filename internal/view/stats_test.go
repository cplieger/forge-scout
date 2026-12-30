package view

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/go/sqlitestore/storetest"
)

// TestADayBeginsAtItsFirstMoment takes days on which the clocks change, at midnight
// too: by the tz database Cuba went from 00:00 to 01:00 on 9 March 2025, and from
// 01:00 back to 00:00 on 2 November.
func TestADayBeginsAtItsFirstMoment(t *testing.T) {
	for _, tc := range []struct {
		zone, now string
		want      []string
	}{
		{"Europe/Paris", "2026-03-30T10:00:00Z", []string{"2026-03-28T23:00:00Z", "2026-03-29T22:00:00Z", "2026-03-30T22:00:00Z"}},
		{"Asia/Kolkata", "2026-12-30T20:00:00Z", []string{"2026-12-29T18:30:00Z", "2026-12-30T18:30:00Z", "2026-12-31T18:30:00Z"}},
		{"America/Havana", "2025-03-09T12:00:00Z", []string{"2025-03-08T05:00:00Z", "2025-03-09T05:00:00Z", "2025-03-10T04:00:00Z"}},
		{"America/Havana", "2025-11-02T12:00:00Z", []string{"2025-11-01T04:00:00Z", "2025-11-02T04:00:00Z", "2025-11-03T05:00:00Z"}},
		{"", "2026-01-01T00:00:00Z", []string{"2025-12-31T00:00:00Z", "2026-01-01T00:00:00Z", "2026-01-02T00:00:00Z"}},
	} {
		zone, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		now, err := time.Parse(time.RFC3339, tc.now)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, d := range lastDays(now, zone, 2) {
			got = append(got, d.UTC().Format(time.RFC3339))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s at %s: %q, want %q", tc.zone, tc.now, got, tc.want)
		}
	}
}

func TestAZoneNobodyKnowsIsRefused(t *testing.T) {
	for _, zone := range []Text{"Europe/Atlantis", "Local", "../../etc/passwd"} {
		_, err := (&Counted{Zone: zone}).bounds(time.Now())
		if e, ok := err.(*httpwire.Error); !ok || e.Code != errcode.Code("zone_unknown") {
			t.Errorf("%s = %v", zone, err)
		}
	}
	if b, err := (&Counted{}).bounds(time.Now()); err != nil || len(b) != 31 {
		t.Errorf("%d bounds without a wish, %v, want 30 days", len(b), err)
	}
}

func TestTheSmallOnesAreTogether(t *testing.T) {
	of := map[string][]float64{"a": {1, 0}, "b": {0, 9}, "c": {3, 3}, "d": {2, 2}, "e": {1, 1}}
	if got := fmt.Sprint(series(of, 2)); got != "[{b [0 9]} {c [3 3]} {d [2 2]} {e [1 1]} {a [1 0]}]" {
		t.Errorf("five = %s", got)
	}
	of["f"] = []float64{0, 1}
	if got := fmt.Sprint(series(of, 2)); got != "[{b [0 9]} {c [3 3]} {d [2 2]} {e [1 1]} {(others) [1 1]}]" {
		t.Errorf("six = %s", got)
	}
	if got := series(nil, 2); len(got) != 0 {
		t.Errorf("none = %v", got)
	}
}

func TestWhatRunsAreToldApartBy(t *testing.T) {
	one := keep.Tally{Web: "https://a", Repo: "group/sub/app", Verdict: forge.VerdictFailing}
	for by, want := range map[SplitBy]string{"": "failing", byResult: "failing", byOwner: "group/sub", byRepository: "group/sub/app"} {
		if got := by.of(&one); got != want {
			t.Errorf("by %q = %q, want %q", by, got, want)
		}
	}
	for name, tc := range map[string]struct {
		q    RunStatsQuery
		want bool
	}{
		"all":                {RunStatsQuery{}, true},
		"its site":           {RunStatsQuery{Site: "https://A"}, true},
		"another site":       {RunStatsQuery{Site: "https://b"}, false},
		"its owner":          {RunStatsQuery{Owner: "Group"}, true},
		"another repository": {RunStatsQuery{Repository: "group/sub/other"}, false},
		"its result":         {RunStatsQuery{Result: Results{"failing"}}, true},
		"another result":     {RunStatsQuery{Result: Results{"passing"}}, false},
	} {
		if got := tc.q.takes(&one); got != tc.want {
			t.Errorf("%s = %v", name, got)
		}
	}
}

func TestTheRepositoryThatFailsMostIsFirst(t *testing.T) {
	fail, pass := forge.VerdictFailing, forge.VerdictPassing
	got := repositoryRows([]keep.Tally{
		{Web: "s", Repo: "a/quiet", Verdict: pass, Runs: 9, Judges: true},
		{Web: "s", Repo: "a/branches", Verdict: fail, Runs: 8},
		{Web: "s", Repo: "a/main", Verdict: fail, Runs: 1, Judges: true},
		{Web: "s", Repo: "a/main", Verdict: fail, Runs: 2, Judges: true, Stretch: 1},
		{Web: "s", Repo: "a/main", Verdict: pass, Runs: 5},
		{Web: "x", Repo: "a/other", Verdict: fail, Runs: 99, Judges: true},
	}, func(t *keep.Tally) bool { return t.Web == "s" })
	want := []RepositoryStats{{"s", "a/main", 8, 3, 3}, {"s", "a/branches", 8, 8, 0}, {"s", "a/quiet", 9, 0, 0}}
	if !slices.Equal(got, want) {
		t.Errorf("rows = %+v, want %+v", got, want)
	}
}

// TestADayEndsWithItsLastCount has two sites count on three days, one of which
// nobody counted.
func TestADayEndsWithItsLastCount(t *testing.T) {
	day := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.UTC) }
	got := openLines([]keep.OpenCount{
		{At: day(27, 23), Site: 1, Pulls: 50},
		{At: day(28, 0), Site: 1, Pulls: 9},
		{At: day(28, 5), Site: 1, Pulls: 1, Issues: 2, Waiting: 3},
		{At: day(28, 4), Site: 2, Pulls: 10, Issues: 20, Waiting: 30},
		{At: day(30, 1), Site: 2, Pulls: 4},
		{At: day(31, 0), Site: 1, Pulls: 50},
	}, []time.Time{day(28, 0), day(29, 0), day(30, 0), day(31, 0)})
	for i, want := range []struct {
		key    string
		values [3]float64
	}{{"pulls", [3]float64{11, math.NaN(), 4}}, {"issues", [3]float64{22, math.NaN(), 0}}, {"waiting", [3]float64{33, math.NaN(), 0}}} {
		if l := got[i]; l.Key != want.key || fmt.Sprint(l.Values) != fmt.Sprint(want.values) {
			t.Errorf("line %d = %+v, want %+v", i, l, want)
		}
	}
}

// TestAFirstReadingUnderWayIsSaid has a connection whose runs were never read whole.
func TestAFirstReadingUnderWayIsSaid(t *testing.T) {
	v := &View{Store: keep.New(storetest.DB(t, keep.Part))}
	c := keep.Connection{Key: "home", Kind: "github", Web: "https://github.com"}
	if err := v.Store.SaveConnection(t.Context(), &c, 0); err != nil {
		t.Fatal(err)
	}
	if r, err := v.runsRead(t.Context()); err != nil || r.State != measure.ReadPartial || r.Reason != "not_read_yet" {
		t.Errorf("before = %+v, %v", r, err)
	}
	if err := v.Store.SaveRead(t.Context(), c.ID, keep.DaysOfRuns, time.Now(), true, ""); err != nil {
		t.Fatal(err)
	}
	if r, err := v.runsRead(t.Context()); err != nil || r.State != measure.ReadComplete {
		t.Errorf("after = %+v, %v", r, err)
	}
}
