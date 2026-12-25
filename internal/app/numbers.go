package app

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/days"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/go/api"
	"github.com/cplieger/go/process/job"
)

// NumbersList is how much there was on each day.
type NumbersList struct {
	// The oldest day first. A day on which nothing was counted is left out.
	Items []NumbersDay `json:"items"`
}

// NumbersDay is how much there was on one day.
type NumbersDay struct {
	Day string `json:"day"` // Such as 2026-12-31, in UTC.
	// What was open at the last count of the day.
	PullRequests int `json:"pull_requests"`
	Issues       int `json:"issues"`
	// What waited: for each kind how many there were for each reason. One with
	// several reasons counts for the most urgent.
	Waiting map[string]map[string]int `json:"waiting"`
	// How the runs ended that began on this day, on every branch.
	Runs NumbersRuns `json:"runs"`
	// In how many repositories what is open was counted.
	Repositories int `json:"repositories"`
	// What could not be read of all of them, so that what was open or waited is
	// not to be relied on: pulls, issues, runs, or a permission.
	Missing []string `json:"missing"`
}

// NumbersRuns is how runs ended.
type NumbersRuns struct {
	Passed int `json:"passed"`
	Failed int `json:"failed"`
	Other  int `json:"other"` // Cancelled, skipped and the like.
	// Had not ended when they were read last, up to two days later.
	Unfinished int `json:"unfinished"`
	// In how many repositories the runs were read. With 0 nobody knows.
	Repositories int `json:"repositories"`
}

type numbersAsk struct {
	From       string `query:"from,optional" max:"10"`        // The first day, such as 2026-12-01; left out for 30 days before the last.
	To         string `query:"to,optional" max:"10"`          // The last day; left out for today.
	Repository string `query:"repository,optional" max:"300"` // Only this one, such as ann/app, also from when it had another name.
	Site       uint64 `query:"site,optional"`                 // Only of this site.
}

func (a *App) numbers(ctx context.Context, in numbersAsk) (NumbersList, error) {
	out := NumbersList{Items: []NumbersDay{}}
	last, err := dayOf("query.to", in.To, time.Now().UTC())
	if err != nil {
		return out, err
	}
	first, err := dayOf("query.from", in.From, last.AddDate(0, 0, -30))
	if err != nil {
		return out, err
	}
	err = a.Reader.DB.View(ctx, func(tx *bolttable.ReadTx) error {
		if _, known, failed := store.Connections.Get(tx, in.Site); failed != nil || in.Site != 0 && !known {
			return cmp.Or(failed, error(api.Refuse(noSite, "")))
		}
		named, failed := store.All(tx, store.Repositories, bolttable.Range{})
		if failed != nil {
			return failed
		}
		sums, failed := days.Sums(tx, days.Name(first), days.Name(last), func(id store.RepoID, d *store.Day) bool {
			path := cmp.Or(named[id].Path, d.Path) // the name of today, where it is still there
			return (in.Site == 0 || d.Connection == in.Site) && (in.Repository == "" || strings.EqualFold(path, in.Repository))
		})
		for i := range sums {
			s := &sums[i]
			out.Items = append(out.Items, NumbersDay{
				Day: s.Day, PullRequests: s.Open.Pulls, Issues: s.Open.Issues, Waiting: s.Open.Waiting, Repositories: s.Repositories,
				Runs: NumbersRuns{Passed: s.Runs.Passed, Failed: s.Runs.Failed, Other: s.Runs.Other, Unfinished: s.Runs.Unfinished, Repositories: s.RunsOf}, Missing: append([]string{}, s.Open.Missing...),
			})
		}
		return failed
	})
	return out, err
}

// dayOf is the day text names, other when it names none.
func dayOf(path, text string, other time.Time) (time.Time, error) {
	if text == "" {
		return other, nil
	}
	day, err := time.Parse(time.DateOnly, text)
	if err != nil {
		return day, api.Faulty(path, "malformed")
	}
	return day, nil
}

// count is the job that counts what there is today.
func (a *App) count(ctx context.Context, _ *job.Run) error {
	return a.Reader.DB.Update(ctx, func(tx *bolttable.Tx) error { return days.Count(tx, time.Now()) })
}
