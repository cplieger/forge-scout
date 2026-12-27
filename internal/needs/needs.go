// Package needs says what waits for the person and why. It is pure: it reads
// what the sites told and does no IO, so the running app and the command that
// compares it with another version judge alike.
package needs

import (
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
)

// Reason is why something waits. Its value is the code a program reads.
type Reason string

// The reasons an item or a workflow can wait for.
const (
	WorkflowFailing  Reason = "workflow_failing"
	ReleaseFailing   Reason = "release_failing"
	ChecksFailing    Reason = "pr_checks_failing"
	Ready            Reason = "pr_ready"
	ReviewRequested  Reason = "review_requested"
	ChangesRequested Reason = "changes_requested"
	Assigned         Reason = "assigned"
	RunWaiting       Reason = "run_waiting"
	FromSomeoneElse  Reason = "from_someone_else"
	Idle             Reason = "idle"
	WorkflowDisabled Reason = "workflow_disabled_inactivity"
)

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
	case WorkflowFailing, ReleaseFailing:
		return Broken
	case Idle, WorkflowDisabled:
		return Stale
	}
	return Decide
}

// Rules are the person's choices that a reason depends on.
type Rules struct {
	Now         time.Time
	CanMerge    map[int64]forge.Known
	IdleAfter   time.Duration
	PersonKnown bool
}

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
	add(it.Why.Owner && r.PersonKnown && !it.Why.Opened && !robot, FromSomeoneElse)
	// What the person only opened in somebody else's project waits for others.
	add(!robot && it.Why != (forge.Why{Opened: true}) && !it.Updated.IsZero() && r.Now.Sub(it.Updated) >= r.IdleAfter, Idle)
	return out
}

// ready reports a pull request the person can merge now. Whatever is not
// known makes it not ready.
func ready(it *forge.Item, r *Rules) bool {
	return !it.Draft && (it.Checks == forge.VerdictPassing || it.Checks == forge.VerdictNone) &&
		it.Mergeable == forge.Yes && it.Queued == forge.No && r.CanMerge[it.RepoID] == forge.Yes
}
