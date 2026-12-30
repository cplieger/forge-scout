// Package needs says what waits for the person and why. It is pure: it reads
// what the sites told and does no IO, so the running app and the command that
// compares it with another version judge alike.
package needs

import (
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
)

// Reason is why something waits. Its value is the code a program reads.
type Reason string

// The reasons an item, a workflow or a finding can wait for.
const (
	WorkflowFailing  Reason = "workflow_failing"
	ReleaseFailing   Reason = "release_failing"
	ChecksFailing    Reason = "pr_checks_failing"
	Ready            Reason = "pr_ready"
	ReviewRequested  Reason = "review_requested"
	ChangesRequested Reason = "changes_requested"
	Assigned         Reason = "assigned"
	Answered         Reason = "answered"
	RunWaiting       Reason = "run_waiting"
	FromSomeoneElse  Reason = "from_someone_else"
	Idle             Reason = "idle"
	WorkflowDisabled Reason = "workflow_disabled_inactivity"
	FindingSevere    Reason = "finding_severe"
	SecretLeaked     Reason = "secret_leaked"
)

// Reasons are all of them, the most pressing first.
var Reasons = []Reason{
	WorkflowFailing, ReleaseFailing, FindingSevere, SecretLeaked, ChecksFailing, Ready, ReviewRequested, ChangesRequested, Assigned, Answered, RunWaiting,
	FromSomeoneElse, Idle, WorkflowDisabled,
}

// Band is how pressing a reason is.
type Band int

// The bands, most pressing first.
const (
	Broken Band = iota + 1
	Decide
	Stale
)

// Band is r's.
func (r Reason) Band() Band {
	switch r {
	case WorkflowFailing, ReleaseFailing, FindingSevere, SecretLeaked:
		return Broken
	case Idle, WorkflowDisabled:
		return Stale
	}
	return Decide
}

// Rules are the person's choices that a reason depends on.
type Rules struct {
	Now      time.Time
	CanMerge map[int64]forge.Known
	// Persons are the accounts at the site, in lower case, of who it can wait for: what
	// one of them wrote is not from somebody else.
	Persons   map[string]bool
	IdleAfter time.Duration
	// People says that an account of anybody is connected there. A group's token is
	// nobody's, so nothing is from somebody else.
	People bool
}

func (r *Rules) person(login string) bool { return r.Persons[strings.ToLower(login)] }

// Item answers why it waits, most pressing first. An item that nothing keeps
// any more waits for nothing.
func Item(it *forge.Item, r *Rules) []Reason {
	if it.Why.None() {
		return nil
	}
	var out []Reason
	add := func(holds bool, reason Reason) {
		if holds {
			out = append(out, reason)
		}
	}
	pull, robot := it.Kind == forge.KindPullRequest, it.Robot == forge.Yes
	add(pull && it.Checks == forge.VerdictFailing, ChecksFailing)
	add(pull && ready(it, r), Ready)
	add(it.Why.Review, ReviewRequested)
	add(it.Why.Opened && it.ChangesRequested == forge.Yes, ChangesRequested)
	add(it.Why.Assigned, Assigned)
	add((it.Why.Opened || it.Why.Assigned) && answered(it, r), Answered)
	add(it.Why.Owner && r.People && !it.Why.Opened && !r.person(it.Author) && !robot, FromSomeoneElse)
	// What the person only opened in somebody else's project waits for others.
	add(!robot && it.Why != (forge.Why{Opened: true}) && !it.Updated.IsZero() && r.Now.Sub(it.Updated) >= r.IdleAfter, Idle)
	return out
}

// answered reports that somebody else had the last word. An item on which
// nobody wrote is not answered, and neither is one whose words were not read.
func answered(it *forge.Item, r *Rules) bool {
	return len(r.Persons) > 0 && it.LastWord != nil && it.LastWord.By != "" && !r.person(it.LastWord.By)
}

// ready reports a pull request the person can merge now. Whatever is not
// known makes it not ready.
func ready(it *forge.Item, r *Rules) bool {
	return !it.Draft && (it.Checks == forge.VerdictPassing || it.Checks == forge.VerdictNone) &&
		it.Mergeable == forge.Yes && it.Queued == forge.No && r.CanMerge[it.RepoID] == forge.Yes
}
