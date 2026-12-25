// Package waiting says what waits for a person, and why. It only looks at what
// the readings stored.
package waiting

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/store"
)

// Reason is why something waits.
type Reason string

// The reasons, the most urgent first.
const (
	MainFails   Reason = "main_fails"
	checksFail  Reason = "checks_fail"
	reviewAsked Reason = "review_asked"
	assigned    Reason = "assigned"
	fromOthers  Reason = "from_others"
	ready       Reason = "ready"
	switchedOff Reason = "switched_off"
	idle        Reason = "idle"
)

var order = []Reason{MainFails, checksFail, reviewAsked, assigned, fromOthers, ready, switchedOff, idle}

// Values are the reasons there are.
func (Reason) Values() []string {
	out := make([]string, len(order))
	for i, r := range order {
		out[i] = string(r)
	}
	return out
}

// Kind is what waits.
type Kind string

// The kinds.
const (
	pullRequest Kind = "pull_request"
	issue       Kind = "issue"
	workflow    Kind = "workflow"
)

// Values are the kinds there are.
func (Kind) Values() []string { return []string{string(pullRequest), string(issue), string(workflow)} }

// idleAfter is how long nothing must have happened in a pull request or
// an issue.
const idleAfter = 30 * 24 * time.Hour

// Item is one thing that waits.
type Item struct {
	Since      time.Time // of the first reason
	Pull       *store.Pull
	Issue      *store.Issue
	Flow       *store.Workflow
	Repository *store.Repository
	ID         string
	Mark       time.Time // when something happened in it last
	Hidden     bool
	Repo       store.RepoID
	Kind       Kind
	Reasons    []Reason // the most urgent first
	Number     int64    // of a pull request or an issue
	Connection uint64
}

// Before reports that a stands before b in the list: by reason, then the one
// that waits longest.
func Before(a, b *Item) int {
	return cmp.Or(cmp.Compare(rank(a), rank(b)), a.Since.Compare(b.Since), cmp.Compare(a.ID, b.ID))
}

func rank(i *Item) int { return slices.Index(order, i.Reasons[0]) }

// All is everything that waits now, in order.
func All(r *bolttable.ReadTx, now time.Time) ([]Item, error) {
	you, err := owners(r)
	if err != nil {
		return nil, err
	}
	repos, err := store.All(r, store.Repositories, bolttable.Range{})
	if err != nil {
		return nil, err
	}
	var out []Item
	add := func(item *Item, id store.RepoID, reasons []Reason, since time.Time) {
		if repo, known := repos[id]; known && len(reasons) > 0 {
			item.Reasons, item.Since, item.Repository, item.Connection, item.Repo = reasons, since, &repo, repo.Connection, id
			out = append(out, *item)
		}
	}
	err = store.PullRequests.Scan(r, bolttable.Range{}, func(id store.NumberID, pull *store.Pull) (bool, error) {
		reasons, since := ofPull(pull, you[repos[id.RepoID].Connection], now)
		add(&Item{ID: id.Name(store.PullName), Mark: pull.Updated, Kind: pullRequest, Number: id.Number, Pull: pull}, id.RepoID, reasons, since)
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	err = store.OpenIssues.Scan(r, bolttable.Range{}, func(id store.NumberID, one *store.Issue) (bool, error) {
		reasons, since := ofIssue(one, you[repos[id.RepoID].Connection], now)
		add(&Item{ID: id.Name(store.IssueName), Mark: one.Updated, Kind: issue, Number: id.Number, Issue: one}, id.RepoID, reasons, since)
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	err = store.Workflows.Scan(r, bolttable.Range{}, func(id store.WorkflowID, flow *store.Workflow) (bool, error) {
		reasons, since := ofWorkflow(flow, repos[id.RepoID].Branch)
		add(&Item{ID: id.Name(), Mark: failingSince(flow), Kind: workflow, Flow: flow}, id.RepoID, reasons, since)
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	hidden, err := store.All(r, store.HiddenOnes, bolttable.Range{})
	for i := range out {
		h, was := hidden[out[i].ID]
		out[i].Hidden = was && still(&h, &out[i])
	}
	slices.SortFunc(out, func(a, b Item) int { return Before(&a, &b) }) //nolint:gocritic // hugeParam: slices fixes it
	return out, err
}

// still reports that i stands as it did when somebody hid it: nothing happened
// in it, and it waits for no other reason. That time went by is none.
func still(h *store.Hidden, i *Item) bool {
	if h.ForGood {
		return true
	}
	return h.Mark.Equal(i.Mark) && !slices.ContainsFunc(i.Reasons, func(r Reason) bool { return r != idle && !slices.Contains(h.Reasons, string(r)) })
}

// Hide is what to keep of i when who hides it now.
func (i *Item) Hide(who string, now time.Time, forGood bool) *store.Hidden {
	h := &store.Hidden{At: now, Mark: i.Mark, By: who, ForGood: forGood}
	for _, r := range i.Reasons {
		h.Reasons = append(h.Reasons, string(r))
	}
	return h
}

// failingSince is when the failures of w began, which a good run ends.
func failingSince(w *store.Workflow) time.Time {
	if w.Verdict == nil {
		return time.Time{}
	}
	return w.Verdict.Now.Since
}

// owners is the login of the person behind each connection.
func owners(r *bolttable.ReadTx) (map[uint64]string, error) {
	out := map[uint64]string{}
	err := store.Connections.Scan(r, bolttable.Range{}, func(id uint64, c *store.Connection) (bool, error) {
		out[id] = c.Person()
		return true, nil
	})
	return out, err
}

// ofPull is why p waits for you. One that the site will merge by itself waits
// for nobody, unless its checks fail or your review is asked. That it is
// assigned to you says nothing when you opened it.
func ofPull(p *store.Pull, you string, now time.Time) (reasons []Reason, since time.Time) {
	add := func(r Reason, t time.Time) {
		if len(reasons) == 0 {
			since = t
		}
		reasons = append(reasons, r)
	}
	if p.Checks == store.ChecksFailing {
		add(checksFail, p.Updated)
	}
	if among(p.Reviewers, you) {
		add(reviewAsked, p.Updated)
	}
	if p.Merges {
		return reasons, since
	}
	if among(p.Assignees, you) && foreign(p.Author, you) {
		add(assigned, p.Updated)
	}
	if !p.Draft && !p.Machine && foreign(p.Author, you) {
		add(fromOthers, p.Created)
	}
	if !p.Draft && p.Mergeable && (p.Checks == store.ChecksPassing || p.Checks == store.ChecksNone) {
		add(ready, p.Updated)
	}
	if now.Sub(p.Updated) >= idleAfter {
		add(idle, p.Updated)
	}
	return reasons, since
}

func ofIssue(i *store.Issue, you string, now time.Time) (reasons []Reason, since time.Time) {
	add := func(r Reason, t time.Time) {
		if len(reasons) == 0 {
			since = t
		}
		reasons = append(reasons, r)
	}
	if among(i.Assignees, you) {
		add(assigned, i.Updated)
	}
	if !i.Machine && foreign(i.Author, you) {
		add(fromOthers, i.Created)
	}
	if now.Sub(i.Updated) >= idleAfter {
		add(idle, i.Updated)
	}
	return reasons, since
}

// foreign reports that author is somebody else than you; nobody is, while you
// are unknown.
func foreign(author, you string) bool { return you != "" && !strings.EqualFold(author, you) }

// among reports that you are one of logins; nobody is, while you are unknown.
func among(logins []string, you string) bool {
	return you != "" && slices.ContainsFunc(logins, func(l string) bool { return strings.EqualFold(l, you) })
}

func ofWorkflow(w *store.Workflow, main string) (reasons []Reason, since time.Time) {
	if w.Verdict != nil && w.Verdict.Failing && w.Branch == main {
		reasons, since = append(reasons, MainFails), w.Verdict.Now.Since
	}
	if w.SwitchedOff {
		if len(reasons) == 0 && w.Verdict != nil {
			since = w.Verdict.Created
		}
		reasons = append(reasons, switchedOff)
	}
	return reasons, since
}
