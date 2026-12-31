package view

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storetest"
)

func utc() *time.Location { return time.UTC }

// as is the caller of a view.
func as(person int64) func(context.Context) (int64, string) {
	return func(context.Context) (int64, string) { return person, "" }
}

// kept gives v a new store, with nothing wrong.
func kept(t *testing.T, v *View) *View {
	t.Helper()
	set := storetest.Create(t, sqlitestore.File{Name: keep.File, Parts: keep.Parts()})
	db, err := set.DB(keep.File)
	if err != nil {
		t.Fatal(err)
	}
	v.Store = keep.New(db)
	v.Needs, err = NewNeeds(func() *sqlitestore.Set { return set }, func(context.Context) ([]health.Condition, []string, error) { return nil, nil, nil },
		func(ctx context.Context) (int64, string) { return v.Caller(ctx) })
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAZoneNobodyKnowsIsRefused(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	at := &View{Zone: func() *time.Location { return paris }}
	for _, zone := range []Text{"Europe/Atlantis", "Local", "../../etc/passwd"} {
		_, err := at.bounds(&Counted{Zone: zone})
		if e, ok := err.(*httpwire.Error); !ok || e.Code != errcode.Code("zone_unknown") {
			t.Errorf("%s = %v", zone, err)
		}
	}
	if b, err := at.bounds(&Counted{}); err != nil || len(b) != 31 || b[0].Location() != paris || b[0].Hour() != 0 {
		t.Errorf("%d bounds without a wish from %v, %v, want 30 days in the time zone of the settings", len(b), b, err)
	}
	if b, err := at.bounds(&Counted{Zone: "Asia/Tokyo"}); err != nil || b[0].Location().String() != "Asia/Tokyo" {
		t.Errorf("the bounds in Tokyo = %v, %v", b, err)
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
	for by, want := range map[SplitBy]string{"": "failing", byResult: "failing", byOwner: "a/group/sub", byRepository: "a/group/sub/app"} {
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
	want := []RepositoryStats{{nil, "s", "a/main", 8, 3, 3}, {nil, "s", "a/branches", 8, 8, 0}, {nil, "s", "a/quiet", 9, 0, 0}}
	if !slices.Equal(got, want) {
		t.Errorf("rows = %+v, want %+v", got, want)
	}
}

// TestADayEndsWithItsLastCount has a site that is read every day but one, one that
// is away since the first day, and one that was taken away then.
func TestADayEndsWithItsLastCount(t *testing.T) {
	day := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 0, 0, 0, time.UTC) }
	got := openLines([]keep.OpenCount{
		{At: day(20, 0), Site: 4, Pulls: 1000},
		{At: day(27, 23), Site: 1, Pulls: 50},
		{At: day(28, 0), Site: 1, Pulls: 9},
		{At: day(28, 3), Site: 3, Pulls: 100, Issues: 200, Waiting: 300},
		{At: day(28, 4), Site: 2, Pulls: 10, Issues: 20, Waiting: 30},
		{At: day(28, 5), Site: 1, Pulls: 1, Issues: 2, Waiting: 3},
		{At: day(30, 1), Site: 1, Pulls: 4},
		{At: day(31, 0), Site: 1, Pulls: 50},
	}, []time.Time{day(28, 0), day(29, 0), day(30, 0), day(31, 0)}, map[int64]bool{1: true, 2: true}, OpenOf("").lines())
	for i, want := range []struct {
		key    string
		values [3]float64
	}{{"pulls", [3]float64{111, math.NaN(), 14}}, {"issues", [3]float64{222, math.NaN(), 20}}, {"waiting", [3]float64{333, math.NaN(), 30}}} {
		if l := got[i]; l.Key != want.key || fmt.Sprint(l.Values) != fmt.Sprint(want.values) {
			t.Errorf("line %d = %+v, want %+v", i, l, want)
		}
	}
}

// TestDaysBeforeASiteWasConnectedAreNotNone asks for thirty days of two sites, the
// second of which has not been read yet.
func TestDaysBeforeASiteWasConnectedAreNotNone(t *testing.T) {
	v := &View{Store: keep.New(storetest.DB(t, keep.Parts()...)), Zone: utc}
	connect := func(key, web string) *keep.Connection {
		t.Helper()
		c := &keep.Connection{Key: key, Kind: "github", Web: web, Owners: []string{"me"}, Shared: true}
		if err := v.Store.SaveConnection(t.Context(), c, 0); err != nil {
			t.Fatal(err)
		}
		return c
	}
	stats := func(days StatDays, site Text) (gaps int, sum float64, read string) {
		t.Helper()
		f, err := v.runStats(t.Context(), httpwire.Call[none, RunStatsQuery, none, none]{Query: RunStatsQuery{Counted: Counted{Days: days, Site: site}}})
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range f.Series[0].Values {
			if n == nil {
				gaps++
			} else {
				sum += *n
			}
		}
		if f.Read != nil {
			read = f.Read.Reason
		}
		return gaps, sum, read
	}
	now := time.Now()
	c := connect("home", "https://github.com")
	repo := forge.Repo{ForgeID: 1, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main"}
	if err := v.Store.SaveRepositories(t.Context(), c.Site, c.ID, "me", now, []forge.Repo{repo}); err != nil {
		t.Fatal(err)
	}
	old := forge.Run{RepoID: 1, ID: 1, Workflow: "ci", Branch: "main", Trigger: forge.TriggerOther, Verdict: forge.VerdictPassing, Started: now.AddDate(0, 0, -20)}
	young := old
	young.ID, young.Started = 2, now
	if _, err := v.Store.SaveRuns(t.Context(), c.Site, now, []forge.Run{old, young}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		what string
		days StatDays
		site Text
		gaps int
		read string
	}{
		{"never read", 9, "", 0, "not_read_yet"},
		{"read whole", 9, "", 0, ""},
		{"thirty days", 30, "", 21, "connected_later"},
		{"another site", 9, "", 0, "not_read_yet"},
		{"the first alone", 9, "https://GitHub.com", 0, ""},
		{"the first alone, connected again later", 30, "https://GitHub.com", 0, "connected_later"},
		{"the second alone", 30, "https://gitlab.com", 21, "not_read_yet"},
	} {
		switch tc.what {
		case "read whole":
			if err := v.Store.SaveRead(t.Context(), c.ID, keep.DaysOfRuns, now, true, ""); err != nil {
				t.Fatal(err)
			}
		case "another site":
			// The first is older now, so the days of the two begin apart.
			lab := connect("lab", "https://gitlab.com")
			if err := v.Store.SaveRepositories(t.Context(), lab.Site, lab.ID, "me", now, []forge.Repo{repo}); err != nil {
				t.Fatal(err)
			}
			if _, err := v.Store.SaveRuns(t.Context(), lab.Site, now, []forge.Run{young}); err != nil {
				t.Fatal(err)
			}
			if err := v.Store.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
				_, err := tx.ExecContext(ctx, `update sites set counted_from = ? where web = 'https://github.com'`, now.AddDate(0, 0, -100).UnixMilli())
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		runs := map[string]float64{"another site": 2, "the first alone, connected again later": 2}
		want, ok := runs[tc.what]
		if !ok {
			want = 1
		}
		if gaps, sum, read := stats(tc.days, tc.site); gaps != tc.gaps || sum != want || read != tc.read {
			t.Errorf("%s: %d gaps, %v runs, %q, want %d, %v, %q", tc.what, gaps, sum, read, tc.gaps, want, tc.read)
		}
	}
	from, err := v.Store.CountedFrom(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	begins := from["https://github.com"]
	for _, first := range []time.Time{begins, begins.Add(-time.Hour)} {
		rows := []RepositoryStats{{Site: "https://github.com"}, {Site: "https://elsewhere.example"}}
		late(rows, from, first)
		if at := rows[0].CountedFrom; (at != nil) != first.Before(begins) || at != nil && !at.Equal(begins) || rows[1].CountedFrom != nil {
			t.Errorf("since %v the rows = %+v, want their beginning at %v", first, rows, begins)
		}
	}
}

// TestASiteThatIsAwayStillCounts asks for two days, on the second of which only one of
// three sites was read. One is still connected.
func TestASiteThatIsAwayStillCounts(t *testing.T) {
	v := &View{Store: keep.New(storetest.DB(t, keep.Parts()...)), Zone: utc, Caller: as(7)}
	now := time.Now().UTC()
	for i, key := range []string{"home", "away", "gone"} {
		c := &keep.Connection{Key: key, Kind: "github", Web: "https://" + key + ".example", Owners: []string{"me"}, Shared: true}
		if err := v.Store.SaveConnection(t.Context(), c, 0); err != nil {
			t.Fatal(err)
		}
		for _, at := range []time.Time{now.AddDate(0, 0, -1), now} {
			if at.Equal(now) && key != "home" {
				continue
			}
			if err := v.Store.SaveOpen(t.Context(), &keep.OpenCount{At: at, Site: c.Site, Pulls: []int{1, 10, 100}[i]}); err != nil {
				t.Fatal(err)
			}
		}
		if key == "gone" {
			if _, err := v.Store.RemoveConnection(t.Context(), key, c.Binding); err != nil {
				t.Fatal(err)
			}
		}
	}
	f, err := v.openStats(t.Context(), httpwire.Call[none, OpenStatsQuery, none, none]{Query: OpenStatsQuery{Counted: Counted{Days: 2}}})
	if err != nil || len(f.Series) == 0 || f.Series[0].Key != "pulls" {
		t.Fatalf("the chart = %+v, %v", f, err)
	}
	if p := f.Series[0].Values; len(p) != 2 || p[0] == nil || p[1] == nil || *p[0] != 111 || *p[1] != 11 {
		t.Errorf("the pull requests = %v, want 111 and then 11", p)
	}
}

// TestHowLongWorkflowsRun has one with enough runs, a slower one, and one with too few.
func TestHowLongWorkflowsRun(t *testing.T) {
	day := func(d int) int64 { return time.Date(2026, 12, d, 5, 0, 0, 0, time.UTC).UnixMilli() }
	twenty := keep.Times{Web: "s", Repo: "a/quick", Path: "ci", Name: "CI", Repaired: 2}
	for i := range 20 {
		twenty.Runs = append(twenty.Runs, keep.Time{At: day(28), Took: int64(20-i) * 1000})
	}
	all := []keep.Times{
		twenty,
		{Web: "s", Repo: "a/few", Path: "ci", Runs: []keep.Time{{At: day(28), Took: 1}, {At: day(28), Took: 1}}},
		{Web: "s", Repo: "a/slow", Path: "nightly", Name: "Nightly", Runs: []keep.Time{{At: day(28), Took: 60_000}, {At: day(30), Took: 50_000}, {At: day(30), Took: 70_000}}},
	}
	want := []WorkflowTimes{
		{Site: "s", Repository: "a/slow", Workflow: "nightly", Name: "Nightly", Runs: 3, MedianMS: 60_000, P95MS: 70_000},
		{Site: "s", Repository: "a/quick", Workflow: "ci", Name: "CI", Runs: 20, MedianMS: 10_000, P95MS: 19_000, Repaired: 2},
	}
	if got := workflowRows(all); !slices.Equal(got, want) {
		t.Errorf("the workflows = %+v, want %+v", got, want)
	}
	bounds := []time.Time{time.UnixMilli(day(28)), time.UnixMilli(day(29)), time.UnixMilli(day(30)), time.UnixMilli(day(31))}
	got := timeLines(all[2:], bounds)
	if text := fmt.Sprint(got); text != "[{median [60 NaN 50]} {p95 [60 NaN 70]}]" {
		t.Errorf("the days = %s", text)
	}
}

// TestDaysThatAreNoLongerKeptAreNotNone keeps a week of an account that is counted for
// long, and asks for a month.
func TestDaysThatAreNoLongerKeptAreNotNone(t *testing.T) {
	v := &View{Store: keep.New(storetest.DB(t, keep.Parts()...)), Zone: utc}
	c := &keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Owners: []string{"me"}, Shared: true}
	now := time.Now()
	if err := v.Store.SaveConnection(t.Context(), c, 0); err != nil {
		t.Fatal(err)
	}
	if err := v.Store.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err1 := tx.ExecContext(ctx, `update sites set counted_from = ?`, now.AddDate(0, 0, -100).UnixMilli())
		_, err2 := tx.ExecContext(ctx, `update connections set created_at = ?`, now.AddDate(0, 0, -100).UnixMilli())
		return errors.Join(err1, err2)
	}); err != nil {
		t.Fatal(err)
	}
	repo := forge.Repo{ForgeID: 1, Ref: "v1.a", Path: "me/app", Owner: "me", DefaultBranch: "main"}
	run := forge.Run{RepoID: 1, ID: 1, Workflow: "ci", Branch: "main", Trigger: forge.TriggerOther, Verdict: forge.VerdictPassing, Started: now.AddDate(0, 0, -5), Took: time.Minute}
	_, err := v.Store.SaveRuns(t.Context(), c.Site, now, nil)
	err = errors.Join(err, v.Store.SaveRepositories(t.Context(), c.Site, c.ID, "me", now, []forge.Repo{repo}), v.Store.SaveRead(t.Context(), c.ID, keep.DaysOfRuns, now, true, ""))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Store.SaveRuns(t.Context(), c.Site, now, []forge.Run{run}); err != nil {
		t.Fatal(err)
	}
	v.Store.KeepHistory(7 * 24 * time.Hour)
	// The first whole day that is kept, of the 30 that end with today: a week is, and 25 hours.
	whole := now.UTC().Add(-7*24*time.Hour-25*time.Hour).Truncate(24*time.Hour).AddDate(0, 0, 1)
	gone := 29 - int(now.UTC().Truncate(24*time.Hour).Sub(whole)/(24*time.Hour))
	if err := v.Store.DropOldRuns(t.Context(), c.Site, now); err != nil {
		t.Fatal(err)
	}
	for days, want := range map[StatDays]struct {
		gaps int
		read string
	}{7: {0, ""}, 30: {gone, "not_kept"}} {
		f, err := v.runStats(t.Context(), httpwire.Call[none, RunStatsQuery, none, none]{Query: RunStatsQuery{Counted: Counted{Days: days}}})
		if err != nil || len(f.Series) != 1 {
			t.Fatalf("the chart = %+v, %v", f, err)
		}
		gaps, read := 0, ""
		for _, n := range f.Series[0].Values {
			if n == nil {
				gaps++
			}
		}
		if f.Read != nil {
			read = f.Read.Reason
		}
		if gaps != want.gaps || read != want.read {
			t.Errorf("%d days: %d gaps, %q, want %d, %q", days, gaps, read, want.gaps, want.read)
		}
	}
	for workflow, want := range map[Text]int{"": 1, "ci": 1, "nightly": 0} {
		f, err := v.timeStats(t.Context(), httpwire.Call[none, TimeStatsQuery, none, none]{Query: TimeStatsQuery{Counted: Counted{Days: 7}, Workflow: workflow}})
		if err != nil || len(f.Series) != 2 {
			t.Fatalf("the times of %q = %+v, %v", workflow, f, err)
		}
		timed := 0
		for _, n := range f.Series[0].Values {
			if n != nil {
				timed++
			}
		}
		if timed != want {
			t.Errorf("%q has times on %d days, want %d", workflow, timed, want)
		}
	}
}

// TestWhatIsOpenByAge counts items around each border, and a finding of each kind.
func TestWhatIsOpenByAge(t *testing.T) {
	v := kept(t, &View{
		Zone: utc, Caller: as(7), LeavesOut: func(_ string, it *forge.Item) int { return it.Number / 99 }, Unread: func(string, *forge.Repo) bool { return false },
	})
	c := &keep.Connection{Key: "home", Kind: "github", Web: "https://github.com", Owners: []string{"me"}, Shared: true}
	if err := v.Store.SaveConnection(t.Context(), c, 0); err != nil {
		t.Fatal(err)
	}
	now, day := time.Now(), 24*time.Hour
	repo := forge.Repo{Path: "me/app", Owner: "me", Ref: "app", ForgeID: 7}
	if err := v.Store.SaveRepositories(t.Context(), c.Site, c.ID, "me", now, []forge.Repo{repo}); err != nil {
		t.Fatal(err)
	}
	var held []forge.Held
	for i, age := range []time.Duration{0, 7*day - time.Minute, 7*day + time.Minute, 30*day - time.Minute, 30*day + time.Minute, 90*day - time.Minute, 90*day + time.Minute, 400 * day, 0} {
		it := forge.Item{Kind: forge.KindPullRequest, Repo: "me/app", RepoRef: "app", Owner: "me", RepoID: 7, Number: i + 1, Created: now.Add(-age), Updated: now, Why: forge.Why{Owner: true}}
		if i == 8 {
			it.Number = 99
		}
		held = append(held, forge.Held{Item: it, Asked: now})
	}
	if err := v.Store.SaveItems(t.Context(), c.Site, c.ID, held, nil); err != nil {
		t.Fatal(err)
	}
	for i, s := range []forge.Severity{forge.SeverityHigh, forge.SeverityHigh, forge.SeverityUnknown} {
		f := forge.Finding{RepoID: 7, Kind: forge.FindingCode, ID: strconv.Itoa(i), Severity: s, Created: now}
		if _, _, err := v.Store.SaveFindings(t.Context(), c.Site, 7, forge.FindingKind([]string{"code", "dependency", "secret"}[i]), []forge.Finding{f}, func(*forge.Finding) bool { return false }); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.Count(t.Context(), c.Site); err != nil {
		t.Fatal(err)
	}
	for of, want := range map[OpenOf]string{
		"":         "pulls 8 issues 0 waiting 0",
		ofPulls:    "under_7_days 2 under_30_days 2 under_90_days 2 older 2",
		ofIssues:   "under_7_days 0 under_30_days 0 under_90_days 0 older 0",
		ofFindings: "critical 0 high 2 medium 0 low 0 info 0 unknown 1",
	} {
		f, err := v.openStats(t.Context(), httpwire.Call[none, OpenStatsQuery, none, none]{Query: OpenStatsQuery{Counted: Counted{Days: 1}, Of: of}})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range f.Series {
			got = append(got, s.Key, strconv.Itoa(int(*s.Values[0])))
		}
		if line := strings.Join(got, " "); line != want || f.Read != nil {
			t.Errorf("of %q: %s, read %+v, want %s", of, line, f.Read, want)
		}
	}
	for why, whole := range map[string]bool{keep.LeftOut: true, forgeapi.CodeRoleRequired: false} {
		if err := v.Store.SaveRead(t.Context(), c.ID, keep.FindingsOf(forge.FindingSecret, "app"), now, false, why); err != nil {
			t.Fatal(err)
		}
		f, err := v.openStats(t.Context(), httpwire.Call[none, OpenStatsQuery, none, none]{Query: OpenStatsQuery{Counted: Counted{Days: 1}, Of: ofFindings}})
		if err != nil || (f.Read == nil) != whole {
			t.Errorf("with a list that is %s the chart is read %+v, %v, want whole %v", why, f.Read, err, whole)
		}
	}
}
