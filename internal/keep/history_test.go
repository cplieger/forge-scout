package keep_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/sqlitestore"
)

const daysOf = 24 * 60

// tallies are what is counted of the days from first on, one line for each.
func tallies(t *testing.T, s *keep.Store, first time.Time, days int) []string {
	t.Helper()
	bounds := make([]time.Time, days+1)
	for i := range bounds {
		bounds[i] = first.Add(time.Duration(i) * 24 * time.Hour)
	}
	all, err := s.Tallies(t.Context(), bounds)
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, len(all))
	for i, c := range all {
		judges := ""
		if c.Judges {
			judges = " judges"
		}
		lines[i] = strings.Join([]string{string(rune('0' + c.Stretch)), c.Repo, string(c.Verdict), string(rune('0'+c.Runs)) + judges}, " ")
	}
	slices.Sort(lines)
	return lines
}

// TestARunIsCountedOnce follows runs from the day they end until they are dropped, read
// again, and too old.
func TestARunIsCountedOnce(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	const pass, fail, pending = forge.VerdictPassing, forge.VerdictFailing, forge.VerdictPending
	day := func(r forge.Run, n int) forge.Run {
		r.Started = at(n * daysOf)
		return r
	}
	runs := []forge.Run{
		day(ran(1, "main", pass, forge.TriggerOther), 0), day(ran(2, "main", fail, forge.TriggerOther), 0), day(ran(3, "next", fail, forge.TriggerPullRequest), 1),
		day(ran(4, "main", pass, forge.TriggerOther), 1), day(ran(5, "main", pending, forge.TriggerOther), 1),
	}
	save := func(asked time.Time, runs ...forge.Run) {
		t.Helper()
		if _, err := s.SaveRuns(t.Context(), site, asked, runs); err != nil {
			t.Fatal(err)
		}
	}
	save(at(daysOf), runs...)
	want := []string{"0 me/app failing 1 judges", "0 me/app passing 1 judges", "1 me/app failing 1", "1 me/app passing 1 judges"}
	check := func(when string, want []string) {
		t.Helper()
		if got := tallies(t, s, at(0), 3); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	check("before any is dropped", want)
	drop := func(day int) {
		t.Helper()
		if err := s.DropOldRuns(t.Context(), site, at(day*daysOf)); err != nil {
			t.Fatal(err)
		}
	}
	drop(12)
	check("without the pull request's", want)
	drop(66)
	if all, err := s.Runs(t.Context()); err != nil || len(all) != 0 {
		t.Errorf("%d runs are left, %v, want none", len(all), err)
	}
	check("without any", want)
	again := runs[1]
	again.Verdict, again.Started = pending, at(2*daysOf)
	save(at(67*daysOf), again)
	check("while one runs once more", want)
	again.Verdict, again.Started = pass, at(2*daysOf)
	save(at(67*daysOf+1), again)
	restarted := []string{"0 me/app passing 1 judges", "1 me/app failing 1", "1 me/app passing 1 judges", "2 me/app passing 1 judges"}
	check("with one started again", restarted)
	drop(68)
	check("without that one", restarted)
	if err := s.DropRepositories(t.Context(), site, first, []forge.Repo{{ForgeID: 11, Ref: "v1.a"}}, nil); err != nil {
		t.Fatal(err)
	}
	check("without the repository", restarted)
	drop(300)
	check("with no word on how long", restarted)
	s.KeepHistory(90 * 24 * time.Hour)
	drop(91)
	check("91 days on", restarted)
	drop(92)
	check("92 days on", restarted[1:])
	drop(200)
	check("200 days on", nil)
}

// TestTheRunsOfWhatGoesAreCountedStill takes a repository and then a connection away
// before their runs are old.
func TestTheRunsOfWhatGoesAreCountedStill(t *testing.T) {
	for name, gone := range map[string]func(s *keep.Store, site, first int64) error{
		"the repository": func(s *keep.Store, site, first int64) error {
			return s.DropRepositories(t.Context(), site, first, []forge.Repo{{ForgeID: 11, Ref: "v1.a"}}, nil)
		},
		"the connection": func(s *keep.Store, _, first int64) error {
			all, err := s.Connections(t.Context())
			if err != nil {
				return err
			}
			for i := range all {
				if all[i].ID == first {
					_, err = s.RemoveConnection(t.Context(), all[i].Key, all[i].Binding)
				}
			}
			return err
		},
		"the old address": func(s *keep.Store, _, _ int64) error {
			if _, err := s.RemoveConnection(t.Context(), "second", 0); err != nil {
				return err
			}
			c, err := s.ConnectionAt(t.Context(), "first")
			if err != nil {
				return err
			}
			c.Web = "https://moved.example"
			return s.SaveConnection(t.Context(), &c, c.Binding)
		},
		"the run": func(s *keep.Store, site, _ int64) error { return s.DropRun(t.Context(), site, 11, 1) },
	} {
		s, site, first, _ := store(t)
		app(t, s, site, first)
		run := ran(1, "main", forge.VerdictFailing, forge.TriggerOther)
		if _, err := s.SaveRuns(t.Context(), site, at(1), []forge.Run{run}); err != nil {
			t.Fatal(err)
		}
		// It runs once more when it goes.
		run.Verdict = forge.VerdictPending
		if _, err := s.SaveRuns(t.Context(), site, at(2), []forge.Run{run}); err != nil {
			t.Fatal(err)
		}
		before := tallies(t, s, at(-daysOf), 3)
		if err := gone(s, site, first); err != nil {
			t.Fatal(err)
		}
		if all, err := s.Runs(t.Context()); err != nil || len(all) != 0 {
			t.Fatalf("without %s %d runs are listed, %v", name, len(all), err)
		}
		if got := tallies(t, s, at(-daysOf), 3); len(before) != 1 || !slices.Equal(got, before) {
			t.Errorf("without %s: %q, want %q", name, got, before)
		}
	}
}

// TestWhatIsGoneIsCountedUnderItsLastName renames a repository that never runs again,
// takes it away, and waits until nothing of it is counted.
func TestWhatIsGoneIsCountedUnderItsLastName(t *testing.T) {
	s, site, first, _ := store(t)
	s.KeepHistory(90 * 24 * time.Hour)
	app(t, s, site, first)
	if _, err := s.SaveRuns(t.Context(), site, at(1), []forge.Run{ran(1, "main", forge.VerdictFailing, forge.TriggerOther)}); err != nil {
		t.Fatal(err)
	}
	renamed := forge.Repo{ForgeID: 11, Ref: "v1.b", Path: "me/other", Owner: "me", DefaultBranch: "main"}
	if err := s.SaveRepositories(t.Context(), site, first, "me", at(2), []forge.Repo{renamed}); err != nil {
		t.Fatal(err)
	}
	if err := s.DropRepositories(t.Context(), site, first, []forge.Repo{renamed}, nil); err != nil {
		t.Fatal(err)
	}
	if got := tallies(t, s, at(-daysOf), 3); len(got) != 1 || !strings.Contains(got[0], " me/other ") {
		t.Errorf("it is counted as %q", got)
	}
	// One that never ran keeps its name for as long as it is there.
	quiet := forge.Repo{ForgeID: 12, Ref: "v1.q", Path: "me/quiet", Owner: "me", DefaultBranch: "main"}
	if err := s.SaveRepositories(t.Context(), site, first, "me", at(3), []forge.Repo{quiet}); err != nil {
		t.Fatal(err)
	}
	names := func() (n int) {
		t.Helper()
		if err := s.DB().Read(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
			return tx.QueryRowContext(ctx, `select count(*) from counted_repositories`).Scan(&n)
		}); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, tc := range []struct{ day, want int }{{1, 2}, {200, 1}} {
		if err := s.DropOldRuns(t.Context(), site, at(tc.day*daysOf)); err != nil {
			t.Fatal(err)
		}
		if n := names(); n != tc.want {
			t.Errorf("on day %d %d names are kept, want %d", tc.day, n, tc.want)
		}
	}
}

// TestHowLongRunsTook times runs, one of which fails, is started again and passes, and
// keeps the history for a week alone.
func TestHowLongRunsTook(t *testing.T) {
	s, site, first, _ := store(t)
	app(t, s, site, first)
	const pass, fail, pending = forge.VerdictPassing, forge.VerdictFailing, forge.VerdictPending
	save := func(minute int, r forge.Run, took time.Duration) {
		t.Helper()
		r.Started, r.Took = at(minute), took
		if _, err := s.SaveRuns(t.Context(), site, at(minute), []forge.Run{r}); err != nil {
			t.Fatal(err)
		}
	}
	save(10, ran(1, "main", pass, forge.TriggerOther), 3*time.Minute)
	save(11, ran(2, "main", fail, forge.TriggerOther), time.Minute)
	save(12, ran(2, "main", pending, forge.TriggerOther), 0)
	save(13, ran(2, "main", pass, forge.TriggerOther), 2*time.Minute)
	save(14, ran(3, "main", pass, forge.TriggerOther), 0)
	save(15, ran(4, "next", pass, forge.TriggerPullRequest), time.Hour)
	save(16, ran(5, "v1.2.3", pass, forge.TriggerOther), 4*time.Minute)
	save(17, ran(6, "v1.2.3", fail, forge.TriggerOther), 5*time.Minute)
	save(18, ran(6, "v1.2.3", fail, forge.TriggerOther), 6*time.Minute)
	save(19, ran(6, "v1.2.3", pass, forge.TriggerOther), 7*time.Minute)
	save(20, ran(6, "v1.2.3", pass, forge.TriggerOther), 8*time.Minute)
	times := func(from, to int) []keep.Times {
		t.Helper()
		all, err := s.RunTimes(t.Context(), at(from), at(to))
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	all := times(0, 60)
	if len(all) != 1 || all[0].Repo != "me/app" || all[0].Web != "https://github.com" || all[0].Path != "ci.yaml" || all[0].Name != "ci" || all[0].Repaired != 2 {
		t.Fatalf("the times = %+v, want those of one workflow with two runs repaired", all)
	}
	runs, err := s.Runs(t.Context())
	if err != nil || len(runs) != 6 {
		t.Fatalf("the runs = %+v, %v, want six", runs, err)
	}
	for _, r := range runs {
		if again := r.ID == 2 || r.ID == 6; r.Repaired != again {
			t.Errorf("run %d is repaired %v, want %v", r.ID, r.Repaired, again)
		}
	}
	var took []time.Duration
	for _, r := range all[0].Runs {
		took = append(took, time.Duration(r.Took)*time.Millisecond)
	}
	slices.Sort(took)
	if want := []time.Duration{2 * time.Minute, 3 * time.Minute, 4 * time.Minute, 8 * time.Minute}; !slices.Equal(took, want) {
		t.Errorf("the runs took %v, want %v", took, want)
	}
	if all = times(12, 14); len(all) != 1 || len(all[0].Runs) != 1 || all[0].Runs[0].At != at(13).UnixMilli() {
		t.Errorf("between two times: %+v, want the one that began there", all)
	}
	from := func() time.Time {
		t.Helper()
		all, err := s.CountedFrom(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return all["https://github.com"]
	}
	if got := from(); !got.Equal(keep.RunsFrom(time.Now())) {
		t.Errorf("at first runs are counted from %v", got)
	}
	s.KeepHistory(7 * 24 * time.Hour)
	for _, tc := range []struct{ day, want int }{{8, 1}, {9, 0}} {
		if err := s.DropOldRuns(t.Context(), site, at(tc.day*daysOf)); err != nil {
			t.Fatal(err)
		}
		if all = times(0, 60); len(all) != tc.want {
			t.Errorf("%d days on: %+v, want %d workflows", tc.day, all, tc.want)
		}
	}
	// What was dropped does not come back when more is kept later.
	later := time.Now().AddDate(0, 0, 100)
	for _, days := range []int{7, 365} {
		s.KeepHistory(time.Duration(days) * 24 * time.Hour)
		if err := s.DropOldRuns(t.Context(), site, later); err != nil {
			t.Fatal(err)
		}
		if got, want := from(), later.Add(-8*24*time.Hour-time.Hour); got.Sub(want).Abs() > time.Second {
			t.Errorf("with %d days kept runs are counted from %v, want %v", days, got, want)
		}
	}
}

// TestTheLastCountOfAQuarterOfAnHourStays counts what is open twice in one and once in
// the next, and again 92 days later.
func TestTheLastCountOfAQuarterOfAnHourStays(t *testing.T) {
	s, site, _, _ := store(t)
	s.KeepHistory(90 * 24 * time.Hour)
	counts := func(all ...keep.OpenCount) (kept []keep.OpenCount) {
		t.Helper()
		for i := range all {
			all[i].Site = site
			if err := s.SaveOpen(t.Context(), &all[i]); err != nil {
				t.Fatal(err)
			}
		}
		kept, err := s.OpenCounts(t.Context(), 0, at(-daysOf))
		if err != nil {
			t.Fatal(err)
		}
		return kept
	}
	const web = "https://github.com"
	full := keep.OpenCount{At: at(14), Pulls: 4, Issues: 5, Waiting: 6, PullAges: [3]int{7, 8, 9}, IssueAges: [3]int{10, 11, 12}, Findings: [6]int{13, 14, 15, 16, 17, 18}}
	first := full
	first.At, first.Web, first.Site = at(0), web, site
	want := []keep.OpenCount{first, {At: at(15), Web: web, Site: site, Pulls: 7}}
	if got := counts(keep.OpenCount{At: at(0), Pulls: 1, Issues: 2, Waiting: 3}, full, keep.OpenCount{At: at(29), Pulls: 7}); !slices.Equal(got, want) {
		t.Errorf("the counts = %+v, want %+v", got, want)
	}
	if got, err := s.OpenCounts(t.Context(), 0, at(20)); err != nil || !slices.Equal(got, want[1:]) {
		t.Errorf("since a later time = %+v, %v, want the last one before it", got, err)
	}
	if got := counts(keep.OpenCount{At: at(92 * daysOf), Issues: 8}); len(got) != 1 || got[0].Issues != 8 {
		t.Errorf("92 days on: %+v, want the last count alone", got)
	}
}

// TestTheDaysSinceABackupAreRead brings a backup back whose newest run is 20 days old.
func TestTheDaysSinceABackupAreRead(t *testing.T) {
	s, site, first, second := store(t)
	app(t, s, site, first)
	now := time.Now()
	last := ran(1, "main", forge.VerdictPassing, forge.TriggerOther)
	last.Started = now.AddDate(0, 0, -20)
	if _, err := s.SaveRuns(t.Context(), site, now, []forge.Run{last}); err != nil {
		t.Fatal(err)
	}
	from := func(what string, want time.Time) {
		t.Helper()
		if got, err := s.FirstRuns(t.Context(), site, now); err != nil || got.Sub(want).Abs() > time.Second {
			t.Errorf("%s the first reading begins at %v, %v, want %v", what, got, err, want)
		}
	}
	from("of a new store", keep.RunsFrom(now))
	if err := s.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error { return keep.Part.Restored(ctx, nil, tx) }); err != nil {
		t.Fatal(err)
	}
	from("after a backup", last.Started)
	// Both are signed in again, and a third that nobody signs in to is no reason to wait.
	if err := s.SaveConnection(t.Context(), &keep.Connection{Key: "third", Kind: "github", Web: "https://github.com", Shared: true}, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.DB().Save(t.Context(), func(ctx context.Context, tx *sqlitestore.Tx) error {
		_, err := tx.ExecContext(ctx, `update connections set token = 'sealed' where key <> 'third'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s.KeepHistory(12 * 24 * time.Hour)
	from("with a short history", now.Add(-12*24*time.Hour-25*time.Hour))
	s.KeepHistory(90 * 24 * time.Hour)
	for i, connection := range []int64{first, second} {
		if err := s.SaveRead(t.Context(), connection, keep.DaysOfRuns, now, true, ""); err != nil {
			t.Fatal(err)
		}
		if err := s.RunsAreRead(t.Context(), site); err != nil {
			t.Fatal(err)
		}
		from([]string{"once one of two connections has read them", "once both have"}[i], []time.Time{last.Started, keep.RunsFrom(now)}[i])
	}
}

// TestADepartureIsKeptAsLongAsHistory has one pull request leave its queue.
func TestADepartureIsKeptAsLongAsHistory(t *testing.T) {
	s, site, first, _ := store(t)
	s.KeepHistory(30 * 24 * time.Hour)
	ask := forge.InQueue{Repo: forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app"}, Numbers: []int{1}}
	for minute, state := range []forge.PlaceState{forge.PlaceWaiting, ""} {
		if err := s.SavePlaces(t.Context(), site, first, at(minute), &ask, []forge.Place{{Number: 1, State: state, Entered: at(0), Branch: "main", Merged: true}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct{ days, kept int }{{29, 1}, {32, 0}} {
		if err := s.DropOldRuns(t.Context(), site, at(step.days*daysOf)); err != nil {
			t.Fatal(err)
		}
		if _, left, err := s.Queues(t.Context(), keep.Everyone, at(-1)); err != nil || len(left) != step.kept {
			t.Errorf("after %d days %d are kept, %v, want %d", step.days, len(left), err, step.kept)
		}
	}
}

// TestAPlaceNobodyLookedAtForLong is one of which nobody knows when it left.
func TestAPlaceNobodyLookedAtForLong(t *testing.T) {
	s, site, first, _ := store(t)
	ask := forge.InQueue{Repo: forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app"}, Numbers: []int{1}}
	for _, look := range []struct {
		state forge.PlaceState
		at    int
	}{{forge.PlaceWaiting, 0}, {"", 2 * daysOf}} {
		if err := s.SavePlaces(t.Context(), site, first, at(look.at), &ask, []forge.Place{{Number: 1, State: look.state, Entered: at(0), Branch: "main"}}); err != nil {
			t.Fatal(err)
		}
	}
	if in, left, err := s.Queues(t.Context(), keep.Everyone, at(-1)); err != nil || len(in)+len(left) != 0 {
		t.Errorf("in line %+v, left %+v, %v, want neither", in, left, err)
	}
}

// TestTheNewestLookAtAPlaceDecides has two connections look, the later answer come
// first, and one pull request come back to its queue unseen.
func TestTheNewestLookAtAPlaceDecides(t *testing.T) {
	s, site, first, second := store(t)
	ask := forge.InQueue{Repo: forge.Repo{ForgeID: 11, Ref: "v1.a", Path: "me/app"}, Numbers: []int{1}}
	look := func(by int64, minute int, state forge.PlaceState, entered int) (in, left int) {
		t.Helper()
		if err := s.SavePlaces(t.Context(), site, by, at(minute), &ask, []forge.Place{{Number: 1, State: state, Entered: at(entered), Branch: "main"}}); err != nil {
			t.Fatal(err)
		}
		places, gone, err := s.Queues(t.Context(), keep.Everyone, at(-daysOf))
		if err != nil {
			t.Fatal(err)
		}
		return len(places), len(gone)
	}
	for i, step := range []struct {
		by              int64
		minute, entered int
		state           forge.PlaceState
		in, left        int
	}{
		{first, 1, 0, forge.PlaceWaiting, 1, 0},
		{second, 5, 0, "", 0, 1},
		{first, 3, 0, forge.PlaceWaiting, 0, 1}, // asked before it left
		{first, 6, 6, forge.PlaceWaiting, 1, 1},
		{second, 9, 8, forge.PlaceWaiting, 1, 2}, // out and in again
		{first, 7, 0, "", 1, 2},
	} {
		if in, left := look(step.by, step.minute, step.state, step.entered); in != step.in || left != step.left {
			t.Errorf("step %d: %d in line, %d left, want %d and %d", i, in, left, step.in, step.left)
		}
	}
	app(t, s, site, first)
	if err := s.DropRepositories(t.Context(), site, first, []forge.Repo{{ForgeID: 11, Ref: "v1.a"}}, nil); err != nil {
		t.Fatal(err)
	}
	if in, _, err := s.Queues(t.Context(), keep.Everyone, at(0)); err != nil || len(in) != 0 {
		t.Errorf("without the repository %+v stand in line, %v", in, err)
	}
}
