package needs

import (
	"cmp"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
)

// FailureLife is how long a failure stays without another judged run.
const FailureLife = 63 * 24 * time.Hour

// Failing is a workflow whose newest judged run failed, on a branch that
// counts or for a version.
type Failing struct {
	Since     time.Time
	Last      forge.Run
	First     int64
	Release   bool
	Repeating bool
}

// lineKey is one line of runs that judges for itself.
type lineKey struct {
	workflow, ref string
	repo          int64
}

// Defined is the workflows a repository has, from a list read whole.
type Defined struct {
	Asked time.Time
	Paths map[string]bool
}

// DefinedBy is what repositories have, from workflows and when each
// repository's were listed.
func DefinedBy(workflows []forge.Workflow, listed map[int64]time.Time) map[int64]Defined {
	out := make(map[int64]Defined, len(listed))
	for id, at := range listed {
		out[id] = Defined{Asked: at, Paths: map[string]bool{}}
	}
	for i := range workflows {
		if w := &workflows[i]; w.State != forge.WorkflowDeleted && out[w.RepoID].Paths != nil {
			out[w.RepoID].Paths[w.Path] = true
		}
	}
	return out
}

// gone reports a workflow that is not in the list although it had run before
// the list was asked for.
func (d Defined) gone(r *forge.Run) bool {
	return !d.Asked.IsZero() && !d.Paths[r.Workflow] && r.Started.Before(d.Asked)
}

// Judge answers what is failing, from every known run and each repository's
// branches that count, its default branch among them. defined holds the
// repositories whose workflows are known: a workflow that is gone fails
// nowhere. The order of runs does not matter, and a run given twice counts
// as its newest attempt.
func Judge(runs []forge.Run, branches map[int64][]string, defined map[int64]Defined, now time.Time) []Failing {
	lines := linesOf(runs, branches)
	passed := map[lineKey]time.Time{}
	var out []Failing
	for k, line := range lines {
		release := !slices.Contains(branches[k.repo], k.ref)
		f, ok := judgeLine(line, now)
		if release && !ok {
			every := lineKey{workflow: k.workflow, repo: k.repo}
			if t := newestPass(line); t.After(passed[every]) {
				passed[every] = t
			}
		}
		if ok && !defined[k.repo].gone(&f.Last) {
			f.Release = release
			out = append(out, f)
		}
	}
	// A newer version that passed the same workflow ends an older one's failure.
	out = slices.DeleteFunc(out, func(f Failing) bool {
		return f.Release && passed[lineKey{workflow: f.Last.Workflow, repo: f.Last.RepoID}].After(f.Last.Created)
	})
	slices.SortFunc(out, func(a, b Failing) int {
		return cmp.Or(a.Since.Compare(b.Since), cmp.Compare(a.Last.RepoID, b.Last.RepoID), cmp.Compare(a.Last.Workflow, b.Last.Workflow), cmp.Compare(a.Last.Branch, b.Last.Branch))
	})
	return out
}

// linesOf is the runs that judge, by the line they judge in.
func linesOf(runs []forge.Run, branches map[int64][]string) map[lineKey][]*attempts {
	lines := map[lineKey][]*attempts{}
	for _, a := range newestAttempts(runs) {
		r := &a.run
		// A pull request's run tests a proposal, whatever its branch is called,
		// so a stranger's fork never judges here.
		if r.Trigger != forge.TriggerOther {
			continue
		}
		if slices.Contains(branches[r.RepoID], r.Branch) || r.Version() {
			k := lineKey{workflow: r.Workflow, ref: r.Branch, repo: r.RepoID}
			lines[k] = append(lines[k], a)
		}
	}
	return lines
}

// judgeLine is the failure line ends in.
func judgeLine(line []*attempts, now time.Time) (Failing, bool) {
	slices.SortFunc(line, func(a, b *attempts) int { return byStart(&a.run, &b.run) })
	var f Failing
	failing := false
	for _, a := range line {
		r := &a.run
		switch r.Verdict {
		case forge.VerdictFailing:
			if !failing {
				f = Failing{Since: r.Started, First: r.ID}
			}
			f.Last, f.Repeating, failing = *r, a.repeating, true
		case forge.VerdictPassing:
			failing = false
		}
	}
	return f, failing && now.Sub(f.Last.Started) < FailureLife
}

func newestPass(line []*attempts) (newest time.Time) {
	for _, a := range line {
		if a.run.Verdict == forge.VerdictPassing && a.run.Created.After(newest) {
			newest = a.run.Created
		}
	}
	return newest
}

// HeldRuns answers the runs that go on only after a person did something, oldest
// first: the newest of each workflow and branch, and the newest of each
// workflow on an open pull request's newest commit, which heads holds by
// repository. A newer run overtakes an older one, and a newer version an older
// version, so a step nobody ever takes does not stay for good.
func HeldRuns(runs []forge.Run, heads map[int64]map[string]bool) []forge.Run {
	newest := map[lineKey]*forge.Run{}
	for _, a := range newestAttempts(runs) {
		r := &a.run
		k := lineKey{workflow: r.Workflow, ref: "branch " + r.Branch, repo: r.RepoID}
		switch {
		case r.Trigger == forge.TriggerPullRequest && !heads[r.RepoID][r.Head]:
			continue
		case r.Trigger == forge.TriggerPullRequest:
			k.ref = "commit " + r.Head
		case r.Version():
			k.ref = "version"
		}
		if was := newest[k]; was == nil || byStart(was, r) < 0 {
			newest[k] = r
		}
	}
	var out []forge.Run
	for _, r := range newest {
		if r.Waiting {
			out = append(out, *r)
		}
	}
	slices.SortFunc(out, func(a, b forge.Run) int { return byStart(&a, &b) })
	return out
}

// attempts is what is known of one run over all its attempts.
type attempts struct {
	run forge.Run
	// repeating is a run whose newest attempt has not ended: run keeps the
	// verdict of the one before.
	repeating bool
}

// newestAttempts is runs with each run once.
func newestAttempts(runs []forge.Run) map[[2]int64]*attempts {
	sorted := make([]*forge.Run, len(runs))
	for i := range runs {
		sorted[i] = &runs[i]
	}
	slices.SortStableFunc(sorted, byStart)
	out := make(map[[2]int64]*attempts, len(runs))
	for _, r := range sorted {
		k := [2]int64{r.RepoID, r.ID}
		if was := out[k]; was != nil && r.Verdict == forge.VerdictPending && was.run.Verdict != forge.VerdictPending {
			was.repeating = true
			continue
		}
		out[k] = &attempts{run: *r}
	}
	return out
}

func byStart(a, b *forge.Run) int {
	return cmp.Or(a.Started.Compare(b.Started), cmp.Compare(a.ID, b.ID))
}
