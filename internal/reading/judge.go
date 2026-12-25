package reading

import (
	"cmp"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
)

// judged is what the runs of a repository say about its workflows.
type judged struct {
	// verdicts by the workflow's file; names as the runs call it.
	verdicts map[string]*store.Verdict
	names    map[string]string
	// pending is when the oldest run began that is not finished.
	pending time.Time
}

// judge goes through the runs created since since, oldest first, and answers
// how each workflow stands on the main branch. before are the verdicts so far;
// whole says that no run was created unseen between them and since.
//
// Only a run that passed or failed counts. One that was cancelled or skipped
// says nothing about the branch, and one a pull request started tests the
// proposal, whatever branch it names.
func judge(before map[string]*store.Verdict, runs []forgeapi.Run, branch string, since time.Time, whole bool) judged {
	out := judged{verdicts: map[string]*store.Verdict{}, names: map[string]string{}}
	runs = slices.Clone(runs)
	slices.SortFunc(runs, func(a, b forgeapi.Run) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.Ref.ID, b.Ref.ID))
	})
	for i := range runs {
		run := &runs[i]
		switch {
		case run.Branch != branch || run.Trigger == forgeapi.TriggerPullRequest || run.WorkflowPath == "":
			continue
		case run.State != forgeapi.RunCompleted:
			out.pending = cmp.Or(out.pending, run.CreatedAt)
			continue
		case run.Conclusion != forgeapi.CheckPassing && run.Conclusion != forgeapi.CheckFailing:
			continue
		}
		path := run.WorkflowPath
		v, seen := out.verdicts[path]
		if !seen {
			v = before[path]
		}
		// Nothing lies unseen before this run if one of this list was judged
		// already, or if the list reaches back to the verdict's own run.
		unbroken := seen || whole || v != nil && !v.Created.Before(since)
		if next := after(v, run, unbroken); next != nil {
			out.verdicts[path], out.names[path] = next, run.Name
		}
	}
	return out
}

// after is the verdict once run ended, nil when run changes nothing: it is
// older than the verdict's own run, or that very run with the same end.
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
		return nil
	case unbroken:
		now := v.Now
		before = &now
	}
	next := &store.Verdict{Created: run.CreatedAt, Before: before, URL: run.WebURL, Run: run.Ref.ID, Failing: failing}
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
	// usualLook covers a run that is started again after it had passed.
	usualLook = 48 * time.Hour
)

// lookFrom is where a reading of repo's runs begins: far enough back for every
// run whose end can still change something. At the start of a day, so that the
// same question is asked all day and GitHub can answer "nothing changed".
func lookFrom(began time.Time, repo *store.Repository, flows map[string]*store.Verdict) time.Time {
	floor := began.Add(-firstLook)
	from := floor
	if !repo.RunsRead.IsZero() {
		from = began.Add(-usualLook)
		earlier := func(t time.Time) {
			if !t.IsZero() && t.Before(from) {
				from = t
			}
		}
		earlier(repo.RunsRead)
		earlier(repo.RunsPending)
		for _, v := range flows {
			if v != nil && v.Failing {
				earlier(v.Created) // it can be started again, and pass
			}
		}
		if from.Before(floor) {
			from = floor
		}
	}
	return from.UTC().Truncate(24 * time.Hour)
}
