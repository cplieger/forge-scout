package needs

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"golang.org/x/mod/semver"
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
	passed := map[lineKey][]forge.Run{}
	var out []Failing
	for k, line := range lines {
		release := !slices.Contains(branches[k.repo], k.ref)
		f, ok := judgeLine(line, now)
		if pass := newestPass(line); release && !ok && pass != nil {
			every := lineKey{workflow: k.workflow, repo: k.repo}
			passed[every] = append(passed[every], *pass)
		}
		if ok && !defined[k.repo].gone(&f.Last) {
			f.Release = release
			out = append(out, f)
		}
	}
	// A newer version that passed the same workflow ends an older one's failure.
	out = slices.DeleteFunc(out, func(f Failing) bool {
		return f.Release && slices.ContainsFunc(passed[lineKey{workflow: f.Last.Workflow, repo: f.Last.RepoID}], func(p forge.Run) bool { return newerVersion(&p, &f.Last) })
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
	// A site that dates no run lets no failure grow old.
	return f, failing && (f.Last.Started.IsZero() || now.Sub(f.Last.Started) < FailureLife)
}

func newestPass(line []*attempts) (newest *forge.Run) {
	for _, a := range line {
		if a.run.Verdict == forge.VerdictPassing && (newest == nil || a.run.Created.After(newest.Created)) {
			newest = &a.run
		}
	}
	return newest
}

// newerVersion reports that a is for a newer version than b, whenever each
// ran: a repair of an old version passes after a new one failed. Names that
// are no whole version are told apart by their time.
func newerVersion(a, b *forge.Run) bool {
	v, w := "v"+strings.TrimPrefix(a.Branch, "v"), "v"+strings.TrimPrefix(b.Branch, "v")
	if semver.IsValid(v) && semver.IsValid(w) {
		return semver.Compare(v, w) > 0
	}
	return a.Created.After(b.Created)
}

// HeldRuns answers the runs that go on only after a person did something, oldest
// first: the newest of each workflow and branch, and the newest of each
// workflow on an open pull request's newest commit, which heads holds by
// repository. A newer run overtakes an older one, and a newer version an older
// version, so a step nobody ever takes does not stay for good.
func HeldRuns(runs []forge.Run, heads map[int64]map[string]bool) []forge.Run {
	newest := map[lineKey]*forge.Run{}
	for _, r := range latestAttempts(runs) {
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
	// run is its newest attempt that passed or failed, or the newest where
	// none did.
	run forge.Run
	// repeating is a run whose newest attempt has not ended.
	repeating bool
}

// judges reports a verdict that says how it went: a run started again and then
// cancelled repairs nothing.
func judges(v forge.Verdict) bool { return v == forge.VerdictPassing || v == forge.VerdictFailing }

// newestAttempts is runs with each run once.
func newestAttempts(runs []forge.Run) map[[2]int64]*attempts {
	out := make(map[[2]int64]*attempts, len(runs))
	for _, r := range oldestFirst(runs) {
		k := [2]int64{r.RepoID, r.ID}
		if was := out[k]; was != nil && judges(was.run.Verdict) && !judges(r.Verdict) {
			was.repeating = r.Verdict == forge.VerdictPending
			continue
		}
		out[k] = &attempts{run: *r}
	}
	return out
}

// latestAttempts is the newest attempt of each run, whatever came of it.
func latestAttempts(runs []forge.Run) map[[2]int64]*forge.Run {
	out := make(map[[2]int64]*forge.Run, len(runs))
	for _, r := range oldestFirst(runs) {
		out[[2]int64{r.RepoID, r.ID}] = r
	}
	return out
}

func oldestFirst(runs []forge.Run) []*forge.Run {
	sorted := make([]*forge.Run, len(runs))
	for i := range runs {
		sorted[i] = &runs[i]
	}
	slices.SortStableFunc(sorted, byStart)
	return sorted
}

func byStart(a, b *forge.Run) int {
	return cmp.Or(a.Started.Compare(b.Started), cmp.Compare(a.ID, b.ID))
}
