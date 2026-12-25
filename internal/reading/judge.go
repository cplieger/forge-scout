package reading

import (
	"cmp"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
)

// pipeline stands for the file of a workflow at a site that has one for each
// repository and does not name it, as GitLab.
const pipeline = "pipeline"

// judge goes through runs, oldest first, and answers how each workflow, by its
// file, stands on the main branch, and when the oldest run began that is not
// finished. before are the verdicts so far. All runs created since since are
// there; whole says that none was created unseen between the verdicts and then.
//
// Only a run that passed or failed counts. One that was cancelled or skipped
// says nothing about the branch, and one a pull request started tests the
// proposal, whatever branch it names.
func judge(before map[string]*store.Verdict, runs []forgeapi.Run, branch string, since time.Time, whole bool) (verdicts map[string]*store.Verdict, pending time.Time) {
	verdicts = map[string]*store.Verdict{}
	slices.SortFunc(runs, func(a, b forgeapi.Run) int { //nolint:gocritic // hugeParam: slices fixes it
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.Ref.ID, b.Ref.ID))
	})
	for i := range runs {
		run := &runs[i]
		switch {
		case run.Branch != branch || run.Trigger == forgeapi.TriggerPullRequest:
			continue
		case run.State != forgeapi.RunCompleted:
			pending = cmp.Or(pending, run.CreatedAt)
			continue
		case run.Conclusion != forgeapi.CheckPassing && run.Conclusion != forgeapi.CheckFailing:
			continue
		}
		path := cmp.Or(run.WorkflowPath, pipeline)
		v, seen := verdicts[path]
		if !seen {
			v = before[path]
		}
		// Nothing lies unseen before this run if one of this list was judged
		// already, or if the list reaches back to the verdict's own run.
		unbroken := seen || whole || v != nil && !v.Created.Before(since)
		if next := after(v, run, unbroken); next != nil {
			verdicts[path] = next
		}
	}
	return verdicts, pending
}

// after is the verdict once run ended, nil when run changes nothing: it is
// older than the verdict's own run, or that very run with the same end. An
// older one that passes among the failures was started again: the failures
// begin anew behind it, and the runs that follow count themselves.
func after(v *store.Verdict, run *forgeapi.Run, unbroken bool) *store.Verdict {
	failing := run.Conclusion == forgeapi.CheckFailing
	var before *store.Failures
	switch {
	case v == nil:
	case v.Run == run.Ref.ID:
		if v.Failing == failing {
			return nil
		}
		before = v.Before
	case cmp.Or(v.Created.Compare(run.CreatedAt), cmp.Compare(v.Run, run.Ref.ID)) > 0:
		if failing || !v.Failing || run.CreatedAt.Before(v.Now.Since) {
			return nil
		}
	case unbroken:
		now := v.Now
		before = &now
	}
	next := &store.Verdict{Created: run.CreatedAt, Before: before, URL: run.WebURL, Name: run.Name, Run: run.Ref.ID, Failing: failing}
	if failing {
		next.Now = store.Failures{Since: run.CreatedAt, Count: 1, AtLeast: before == nil}
		if before != nil && before.Count > 0 {
			next.Now = store.Failures{Since: before.Since, Count: before.Count + 1, AtLeast: before.AtLeast}
		}
	}
	return next
}

const (
	// firstLook is how far back the first reading of a repository's runs goes:
	// a workflow that runs once a month shows too.
	firstLook = 35 * 24 * time.Hour
	// usualLook is how far every reading goes back at least, for runs that are
	// started again soon.
	usualLook = 48 * time.Hour
	// again is how long GitHub lets a run be started again, and a day more.
	again = 31 * 24 * time.Hour
)

// lookFrom is where a reading of repo's runs begins. At the start of a day, so
// that the same question is asked all day and GitHub can answer "nothing
// changed".
func lookFrom(began time.Time, repo *store.Repository) time.Time {
	from := began.Add(-firstLook)
	if !repo.RunsRead.IsZero() {
		usual := began.Add(-usualLook)
		for _, t := range []time.Time{repo.RunsRead, repo.RunsPending} {
			if !t.IsZero() && t.Before(usual) {
				usual = t
			}
		}
		if usual.After(from) {
			from = usual
		}
	}
	return from.UTC().Truncate(24 * time.Hour)
}
