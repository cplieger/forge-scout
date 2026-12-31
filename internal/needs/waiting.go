package needs

import (
	"strconv"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
)

// Waiting is one reason why one item or one line of runs waits.
type Waiting struct {
	// Since is when the reason began, by the site's own facts, so that it is
	// the same after an empty start. Zero where the site tells none.
	Since  time.Time
	Reason Reason
	// Mark is what the reason was raised on: while it is the same, a person who
	// muted the reason is not told of it again.
	Mark string
	// Workflow and Branch name a line of runs, empty for an item.
	Workflow string
	Branch   string
	// Commit is a pull request's, for a run of one: branches of two forks can
	// have one name.
	Commit string
	// Finding is a finding's kind and number, empty for everything else.
	Finding string
	// Item is where the item is, empty for a line of runs.
	Item   forge.Address
	RepoID int64
	// Person is for whom alone it waits, 0 for everybody.
	Person int64
	// Run is the run that shows it, 0 for an item.
	Run int64
	// Oldest says that Since and Mark are of the oldest run that is left, since runs are not
	// kept for ever, so one that is known from before counts.
	Oldest bool
}

// Items answers every reason of every item.
func Items(items []forge.Item, r *Rules) []Waiting {
	var out []Waiting
	for i := range items {
		it := &items[i]
		for _, reason := range Item(it, r) {
			out = append(out, Waiting{Reason: reason, Item: it.Address(), RepoID: it.RepoID, Since: since(it, reason, r), Mark: mark(it, reason)})
		}
	}
	return out
}

func since(it *forge.Item, reason Reason, r *Rules) time.Time {
	switch reason {
	case FromSomeoneElse:
		return it.Created
	case Answered:
		return it.LastWord.At
	case Idle:
		return it.Updated.Add(r.IdleAfter)
	}
	return it.Updated
}

func mark(it *forge.Item, reason Reason) string {
	switch reason {
	case ChecksFailing, Ready, ChangesRequested:
		return it.Head
	case Answered:
		return it.LastWord.By + " " + strconv.FormatInt(it.LastWord.At.UnixMilli(), 10)
	case FromSomeoneElse, Idle:
		return strconv.FormatInt(it.Updated.UnixMilli(), 10)
	}
	return ""
}

// Runs answers the reasons that lines of runs have: failing workflows and
// releases, and runs that wait for somebody.
func Runs(failing []Failing, held []forge.Run) []Waiting {
	out := make([]Waiting, 0, len(failing)+len(held))
	for i := range failing {
		f := &failing[i]
		reason := WorkflowFailing
		if f.Release {
			reason = ReleaseFailing
		}
		w := ofRun(&f.Last, reason)
		w.Since, w.Mark, w.Oldest = f.Since, strconv.FormatInt(f.First, 10), f.Oldest
		out = append(out, w)
	}
	for i := range held {
		w := ofRun(&held[i], RunWaiting)
		w.Since, w.Mark = held[i].Started, strconv.FormatInt(held[i].ID, 10)
		out = append(out, w)
	}
	return out
}

// Workflows answers the workflows that the site switched off because nothing
// happened for long. They have no mark: since when they are off is known only to who
// has seen it.
func Workflows(all []forge.Workflow) []Waiting {
	var out []Waiting
	for i := range all {
		if w := &all[i]; w.State == forge.WorkflowOffInactivity {
			out = append(out, Waiting{Reason: WorkflowDisabled, RepoID: w.RepoID, Workflow: w.Path, Since: w.OffSince})
		}
	}
	return out
}

// Findings answers the leaked secrets, and the findings of critical or high
// security severity: how a tool rates its own style rules is none.
func Findings(all []forge.Finding) []Waiting {
	var out []Waiting
	for i := range all {
		f := &all[i]
		w := Waiting{Reason: SecretLeaked, RepoID: f.RepoID, Finding: string(f.Kind) + " " + f.ID, Since: f.Created, Mark: strconv.FormatInt(f.Created.UnixMilli(), 10)}
		if !f.Leaked {
			if !f.Rated || f.Severity != forge.SeverityCritical && f.Severity != forge.SeverityHigh {
				continue
			}
			w.Reason = FindingSevere
		}
		out = append(out, w)
	}
	return out
}

func ofRun(r *forge.Run, reason Reason) Waiting {
	w := Waiting{Reason: reason, RepoID: r.RepoID, Workflow: r.Workflow, Branch: r.Branch, Run: r.ID}
	if r.Trigger == forge.TriggerPullRequest {
		w.Commit = r.Head
	}
	return w
}
