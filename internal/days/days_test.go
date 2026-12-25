package days

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
)

var (
	noon = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	app  = store.RepoID{Server: 1, Repo: 7}
)

type book struct {
	*testing.T
	db *bolttable.DB
}

// newBook is a store with one repository of connection 1, read whole at noon.
func newBook(t *testing.T) *book {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "app.db"), bolttable.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(t.Context()) })
	b := &book{t, db}
	b.save(func(tx *bolttable.Tx) error {
		err := store.Connections.Put(tx, 1, &store.Connection{Account: "ann"})
		if err == nil {
			err = store.PullRequests.Put(tx, store.NumberID{RepoID: app, Number: 1}, &store.Pull{Author: "bob", Created: noon, Updated: noon})
		}
		if err == nil {
			err = store.OpenIssues.Put(tx, store.NumberID{RepoID: app, Number: 2}, &store.Issue{Author: "ann", Created: noon, Updated: noon})
		}
		return err
	})
	b.read(noon, store.Kinds...)
	return b
}

func (b *book) save(f func(tx *bolttable.Tx) error) {
	b.Helper()
	if err := b.db.Update(b.Context(), f); err != nil {
		b.Fatal(err)
	}
}

// read says that kinds were read whole at t.
func (b *book) read(t time.Time, kinds ...string) {
	b.Helper()
	b.save(func(tx *bolttable.Tx) error {
		for _, kind := range kinds {
			if err := store.Readings.Put(tx, store.ReadingID{Connection: 1, Kind: kind}, &store.Reading{Whole: t}); err != nil {
				return err
			}
			if kind == store.Runs {
				if err := store.Repositories.Put(tx, app, &store.Repository{Path: "ann/app", Connection: 1, RunsRead: t}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (b *book) count(now time.Time) {
	b.Helper()
	b.save(func(tx *bolttable.Tx) error { return Count(tx, now) })
}

func (b *book) sums(first, last string) (out []Sum) {
	b.Helper()
	err := b.db.View(b.Context(), func(tx *bolttable.ReadTx) (err error) {
		out, err = Sums(tx, first, last, func(*store.Day) bool { return true })
		return err
	})
	if err != nil {
		b.Fatal(err)
	}
	return out
}

// TestADay holds that the last full count of a day stands, and that what was
// not read is named and not counted as nothing.
func TestADay(t *testing.T) {
	b := newBook(t)
	b.count(noon)
	b.save(func(tx *bolttable.Tx) error {
		return store.PullRequests.Put(tx, store.NumberID{RepoID: app, Number: 3}, &store.Pull{Author: "bob", Created: noon, Updated: noon})
	})
	b.count(noon.Add(time.Hour))
	got := b.sums("2026-06-15", "2026-06-15")
	if len(got) != 1 || got[0].Open.Pulls != 2 || got[0].Open.Issues != 1 || got[0].Open.Waiting["from_others"] != 2 || got[0].Repositories != 1 || !slices.Equal(got[0].Open.Missing, []string{"runs"}) {
		t.Fatalf("the day = %+v; the runs of it were not read yet", got)
	}

	b.save(func(tx *bolttable.Tx) error { // the site does not answer any more, and its list is as old as it is
		_, err := store.PullRequests.Delete(tx, store.NumberID{RepoID: app, Number: 3})
		return err
	})
	b.count(noon.Add(5 * time.Hour))
	if got = b.sums("2026-06-15", "2026-06-15"); got[0].Open.Pulls != 2 {
		t.Errorf("a count of old readings took the place of a full one: %+v", got)
	}
	b.count(noon.Add(24 * time.Hour))
	b.read(noon.Add(48*time.Hour), store.Pulls, store.Runs)
	b.count(noon.Add(48 * time.Hour))
	got = b.sums("2026-06-16", "2026-06-17")
	if len(got) != 2 || !slices.Equal(got[0].Open.Missing, []string{"issues", "pulls", "runs"}) || !slices.Equal(got[1].Open.Missing, []string{"issues", "runs"}) {
		t.Errorf("days that were not read = %+v", got)
	}
}

// TestRuns holds that runs count on the day they began, that reading them again
// counts them once, and that a day before the reading stays as it is.
func TestRuns(t *testing.T) {
	b := newBook(t)
	run := func(day int, state forgeapi.RunState, end forgeapi.CheckState) forgeapi.Run {
		return forgeapi.Run{CreatedAt: noon.AddDate(0, 0, day), State: state, Conclusion: end}
	}
	read := func(from int, runs ...forgeapi.Run) {
		b.save(func(tx *bolttable.Tx) error {
			return Runs(tx, app, &store.Repository{Path: "ann/app", Connection: 1}, runs, noon.Truncate(24*time.Hour).AddDate(0, 0, from), noon)
		})
	}
	read(-2, run(-2, forgeapi.RunCompleted, forgeapi.CheckFailing), run(-1, forgeapi.RunCompleted, forgeapi.CheckPassing), run(0, forgeapi.RunInProgress, 0))
	if got := b.sums("2026-06-15", "2026-06-15"); len(got) != 1 || got[0].Runs != (store.Ended{}) {
		t.Errorf("a run that is not finished counts: %+v", got)
	}
	for range 2 {
		read(-1, run(-1, forgeapi.RunCompleted, forgeapi.CheckPassing), run(-1, forgeapi.RunCompleted, forgeapi.CheckCancelled), run(0, forgeapi.RunCompleted, forgeapi.CheckPassing))
	}
	got := b.sums("2026-06-01", "2026-06-15")
	want := []store.Ended{{Failed: 1}, {Passed: 1, Other: 1}, {Passed: 1}}
	if len(got) != 3 {
		t.Fatalf("the days = %+v", got)
	}
	for i := range got {
		if got[i].Runs != want[i] || got[i].Day != []string{"2026-06-13", "2026-06-14", "2026-06-15"}[i] || got[i].Repositories != 0 {
			t.Errorf("day %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	b.count(noon)
	if got = b.sums("2026-06-15", "2026-06-15"); len(got[0].Open.Missing) != 0 || got[0].Runs.Passed != 1 || got[0].Open.Pulls != 1 {
		t.Errorf("both together = %+v", got)
	}
}

// TestHowLong holds that a day stays for 25 months, whatever becomes of its
// repository, and goes with its connection.
func TestHowLong(t *testing.T) {
	b := newBook(t)
	b.count(noon)
	b.save(func(tx *bolttable.Tx) error { return store.DropRepo(tx, app) })
	b.count(noon.AddDate(0, 25, 0))
	if got := b.sums("2026-01-01", "2030-01-01"); len(got) != 1 {
		t.Errorf("after 25 months = %+v", got)
	}
	b.count(noon.AddDate(0, 25, 1))
	if got := b.sums("2026-01-01", "2030-01-01"); len(got) != 0 {
		t.Errorf("a day later = %+v", got)
	}
	b = newBook(t)
	b.count(noon)
	b.save(func(tx *bolttable.Tx) error {
		_, err := store.DropConnection(tx, 1)
		return err
	})
	if got := b.sums("2026-01-01", "2030-01-01"); len(got) != 0 {
		t.Errorf("without its connection = %+v", got)
	}
}
