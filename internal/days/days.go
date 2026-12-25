// Package days keeps how much there was on each day, for charts: what was open,
// what waited and why, and how the runs ended, for every repository. Nobody can
// fetch that later, so it is in every copy.
package days

import (
	"maps"
	"slices"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forge-scout/internal/waiting"
	"github.com/cplieger/forgeapi/v3"
)

const (
	// fresh is how old a reading may be for what it read to count as today's.
	fresh = 3 * time.Hour
	// kept is how many months a day stays.
	kept = 25
	form = time.DateOnly
)

// Name is the day t is in, in UTC, as every site counts.
func Name(t time.Time) string { return t.UTC().Format(form) }

// Count writes what there is now into today's records, so that the last count
// of a day stands, and deletes the days that are too old. What was not read
// lately is named as missing, and never put in the place of a fuller count.
func Count(tx *bolttable.Tx, now time.Time) error {
	r := tx.Read()
	repos, err := store.All(r, store.Repositories, bolttable.Range{})
	if err != nil {
		return err
	}
	counts := make(map[store.RepoID]*store.Counted, len(repos))
	for id := range repos {
		repo := repos[id]
		missing, err := stale(r, &repo, now)
		if err != nil {
			return err
		}
		counts[id] = &store.Counted{Waiting: map[string]int{}, Missing: missing}
	}
	if err := tally(r, counts, now); err != nil {
		return err
	}
	for id, open := range counts {
		repo := repos[id]
		err := change(tx, store.DayID{Day: Name(now), RepoID: id}, &repo, func(day *store.Day) {
			if day.Open == nil || len(open.Missing) <= len(day.Open.Missing) {
				day.Open = open
			}
		})
		if err != nil {
			return err
		}
	}
	return forget(tx, Name(now.UTC().AddDate(0, -kept, 0)))
}

// stale are the readings of repo that are too old to count.
func stale(r *bolttable.ReadTx, repo *store.Repository, now time.Time) (out []string, err error) {
	for _, kind := range store.Kinds {
		whole := repo.RunsRead
		if kind != store.Runs {
			reading, _, err := store.Readings.Get(r, store.ReadingID{Connection: repo.Connection, Kind: kind})
			if err != nil {
				return nil, err
			}
			whole = reading.Whole
		}
		if now.Sub(whole) > fresh {
			out = append(out, kind)
		}
	}
	return out, nil
}

// tally adds up what is stored.
func tally(r *bolttable.ReadTx, counts map[store.RepoID]*store.Counted, now time.Time) error {
	err := store.PullRequests.Scan(r, bolttable.Range{}, func(id store.NumberID, _ *store.Pull) (bool, error) {
		if open := counts[id.RepoID]; open != nil {
			open.Pulls++
		}
		return true, nil
	})
	if err != nil {
		return err
	}
	err = store.OpenIssues.Scan(r, bolttable.Range{}, func(id store.NumberID, _ *store.Issue) (bool, error) {
		if open := counts[id.RepoID]; open != nil {
			open.Issues++
		}
		return true, nil
	})
	if err != nil {
		return err
	}
	all, err := waiting.All(r, now)
	for i := range all {
		if open := counts[all[i].Repo]; open != nil {
			open.Waiting[string(all[i].Reasons[0])]++
		}
	}
	return err
}

// Runs writes how the runs of a repository ended, for each day from since on,
// which is the start of one. runs are all that were created since then.
func Runs(tx *bolttable.Tx, id store.RepoID, repo *store.Repository, runs []forgeapi.Run, since, now time.Time) error {
	byDay := map[string]store.Ended{}
	for at := since; !at.After(now); at = at.AddDate(0, 0, 1) {
		byDay[Name(at)] = store.Ended{}
	}
	for i := range runs {
		name := Name(runs[i].CreatedAt)
		ended, asked := byDay[name]
		if !asked || runs[i].State != forgeapi.RunCompleted {
			continue
		}
		switch runs[i].Conclusion {
		case forgeapi.CheckPassing:
			ended.Passed++
		case forgeapi.CheckFailing:
			ended.Failed++
		default:
			ended.Other++
		}
		byDay[name] = ended
	}
	for name, ended := range byDay {
		if err := change(tx, store.DayID{Day: name, RepoID: id}, repo, func(day *store.Day) { day.Runs = &ended }); err != nil {
			return err
		}
	}
	return nil
}

// change is one save of a day, and none when nothing is different.
func change(tx *bolttable.Tx, id store.DayID, repo *store.Repository, edit func(*store.Day)) error {
	day, had, err := store.Days.Get(tx.Read(), id)
	if err != nil {
		return err
	}
	was := day
	day.Path, day.Connection = repo.Path, repo.Connection
	edit(&day)
	if had && day.Path == was.Path && day.Connection == was.Connection && same(day.Runs, was.Runs) && sameOpen(day.Open, was.Open) {
		return nil
	}
	return store.Days.Put(tx, id, &day)
}

func same(a, b *store.Ended) bool { return a == b || a != nil && b != nil && *a == *b }

func sameOpen(a, b *store.Counted) bool {
	return a == b || a != nil && b != nil && a.Pulls == b.Pulls && a.Issues == b.Issues && maps.Equal(a.Waiting, b.Waiting) && slices.Equal(a.Missing, b.Missing)
}

// forget deletes the days before first.
func forget(tx *bolttable.Tx, first string) error {
	var old []store.DayID
	err := store.Days.Scan(tx.Read(), store.Between("", first), func(id store.DayID, _ *store.Day) (bool, error) {
		old = append(old, id)
		return true, nil
	})
	for _, id := range old {
		if err != nil {
			break
		}
		_, err = store.Days.Delete(tx, id)
	}
	return err
}

// Sum is a day of several repositories together.
type Sum struct {
	Day          string
	Open         store.Counted // as far as it was counted
	Runs         store.Ended   // as far as they were read
	Repositories int           // how many of them were counted
}

// Sums adds up the days from first to last, both included, of what want takes.
// A day nobody counted is not there.
func Sums(r *bolttable.ReadTx, first, last string, want func(*store.Day) bool) ([]Sum, error) {
	var out []Sum
	err := store.Days.Scan(r, store.Between(first, last+"~"), func(id store.DayID, day *store.Day) (bool, error) {
		if !want(day) {
			return true, nil
		}
		if len(out) == 0 || out[len(out)-1].Day != id.Day {
			out = append(out, Sum{Day: id.Day, Open: store.Counted{Waiting: map[string]int{}}})
		}
		add(&out[len(out)-1], day)
		return true, nil
	})
	return out, err
}

func add(sum *Sum, day *store.Day) {
	missing := []string{}
	if day.Runs == nil {
		missing = append(missing, store.Runs)
	} else {
		sum.Runs.Passed += day.Runs.Passed
		sum.Runs.Failed += day.Runs.Failed
		sum.Runs.Other += day.Runs.Other
	}
	if day.Open == nil {
		missing = append(missing, store.Pulls, store.Issues)
	} else {
		sum.Repositories++
		sum.Open.Pulls += day.Open.Pulls
		sum.Open.Issues += day.Open.Issues
		for reason, n := range day.Open.Waiting {
			sum.Open.Waiting[reason] += n
		}
		missing = append(missing, day.Open.Missing...)
	}
	for _, kind := range missing {
		if !slices.Contains(sum.Open.Missing, kind) {
			sum.Open.Missing = append(sum.Open.Missing, kind)
		}
	}
	slices.Sort(sum.Open.Missing)
}
