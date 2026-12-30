package keep_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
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

// TestARunIsCountedOnce follows runs from the day they end until they are put away,
// read again, and too old.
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
	check("before any is put away", want)
	drop := func(day int) {
		t.Helper()
		if err := s.DropOldRuns(t.Context(), site, at(day*daysOf)); err != nil {
			t.Fatal(err)
		}
	}
	drop(12)
	check("with the pull request's put away", want)
	drop(66)
	if all, err := s.Runs(t.Context()); err != nil || len(all) != 0 {
		t.Errorf("%d runs are left, %v, want all put away", len(all), err)
	}
	check("with all put away", want)
	again := runs[1]
	again.Verdict, again.Started = pass, at(2*daysOf)
	save(at(67*daysOf), again)
	restarted := []string{"0 me/app passing 1 judges", "1 me/app failing 1", "1 me/app passing 1 judges", "2 me/app passing 1 judges"}
	check("with one started again", restarted)
	drop(68)
	check("with that one put away again", restarted)
	if err := s.DropRepositories(t.Context(), site, first, []forge.Repo{{ForgeID: 11, Ref: "v1.a"}}, nil); err != nil {
		t.Fatal(err)
	}
	check("without the repository", restarted)
	drop(91)
	check("91 days on", restarted[1:])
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
	} {
		s, site, first, _ := store(t)
		app(t, s, site, first)
		if _, err := s.SaveRuns(t.Context(), site, at(1), []forge.Run{ran(1, "main", forge.VerdictFailing, forge.TriggerOther)}); err != nil {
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

// TestTheLastCountOfAnHourStays counts what is open twice in one hour and once in
// the next, and again 91 days later.
func TestTheLastCountOfAnHourStays(t *testing.T) {
	s, site, _, _ := store(t)
	counts := func(all ...keep.OpenCount) (kept []keep.OpenCount) {
		t.Helper()
		for i := range all {
			all[i].Site = site
			if err := s.SaveOpen(t.Context(), &all[i]); err != nil {
				t.Fatal(err)
			}
		}
		kept, err := s.OpenCounts(t.Context(), at(-daysOf))
		if err != nil {
			t.Fatal(err)
		}
		return kept
	}
	const web = "https://github.com"
	want := []keep.OpenCount{{At: at(0), Web: web, Site: site, Pulls: 4, Issues: 5, Waiting: 6}, {At: at(60), Web: web, Site: site, Pulls: 7}}
	if got := counts(keep.OpenCount{At: at(0), Pulls: 1, Issues: 2, Waiting: 3}, keep.OpenCount{At: at(20), Pulls: 4, Issues: 5, Waiting: 6}, keep.OpenCount{At: at(70), Pulls: 7}); !slices.Equal(got, want) {
		t.Errorf("the counts = %+v, want %+v", got, want)
	}
	if got := counts(keep.OpenCount{At: at(91 * daysOf), Issues: 8}); len(got) != 1 || got[0].Issues != 8 {
		t.Errorf("91 days on: %+v, want the last count alone", got)
	}
}
