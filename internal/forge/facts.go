package forge

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Known says whether a site has told a yes-or-no fact. Its zero value is not
// known, which is never the same as no.
type Known int8

// The Known members.
const (
	NotKnown Known = iota
	Yes
	No
)

// KnownOf is b as a fact the site told.
func KnownOf(b bool) Known {
	if b {
		return Yes
	}
	return No
}

// Kind is what an item is. Its value is the kind label a metric carries.
type Kind string

// The Kind members.
const (
	KindPullRequest Kind = "pull_request"
	KindIssue       Kind = "issue"
)

// Verdict is how checks or a run ended.
type Verdict string

// The Verdict members. VerdictNone is a commit with no checks at all.
const (
	VerdictUnknown Verdict = ""
	VerdictPassing Verdict = "passing"
	VerdictFailing Verdict = "failing"
	VerdictPending Verdict = "pending"
	VerdictNone    Verdict = "none"
	// VerdictUnreadable is of checks that the site refuses to the token.
	VerdictUnreadable Verdict = "unreadable"
	VerdictNeutral    Verdict = "neutral"
	VerdictCancelled  Verdict = "cancelled"
	VerdictSkipped    Verdict = "skipped"
)

// Why is why the app keeps an open item. An item with none is no longer the
// person's.
type Why struct {
	// Owner is an item in a repository of an owner whose items are all the
	// person's.
	Owner bool
	// Opened, Assigned and Review are the person's own part in it.
	Opened   bool
	Assigned bool
	Review   bool
}

// None reports whether nothing keeps the item.
func (w Why) None() bool { return w == Why{} }

// Or is what either of w and o keeps an item for.
func (w Why) Or(o Why) Why {
	return Why{Owner: w.Owner || o.Owner, Opened: w.Opened || o.Opened, Assigned: w.Assigned || o.Assigned, Review: w.Review || o.Review}
}

// Without is what of w is left when o falls away.
func (w Why) Without(o Why) Why {
	return Why{Owner: w.Owner && !o.Owner, Opened: w.Opened && !o.Opened, Assigned: w.Assigned && !o.Assigned, Review: w.Review && !o.Review}
}

// Repo is a repository as its site tells it.
type Repo struct {
	Path          string
	Owner         string
	DefaultBranch string
	URL           string
	// Ref is how the reading addresses the repository.
	Ref string
	// Methods are the [MergeMethods] it allows, with a blank between two. It is
	// empty where the site names none.
	Methods string
	// Branches are those that a person wants to count beside the default one, each on
	// a line of its own.
	Branches string
	ForgeID  int64
	Archived bool
	// LeftOut is one that a person does not want to read.
	LeftOut bool
	Fork    bool
	Private bool
	// Push is whether the account may push there, and so merge.
	Push Known
}

// MergeMethods are how the sites put a pull request's commits on its target.
var MergeMethods = []string{"merge", "squash", "rebase", "rebase-merge", "fast-forward-only"}

// Unread reports a repository whose items, runs and findings are not read: the
// site refuses every action in an archived one.
func (r *Repo) Unread() bool { return r.Archived || r.LeftOut }

// Counting are the branches on which a failed workflow is a failure.
func (r *Repo) Counting() []string {
	return append([]string{r.DefaultBranch}, strings.Fields(r.Branches)...)
}

// Word is who wrote last on an item, robots left out, By empty where nobody
// did.
type Word struct {
	At time.Time
	By string
}

// Item is an open pull request or issue as its site tells it.
type Item struct {
	Created time.Time
	Updated time.Time
	// LastWord is nil where it was not read, or where the newest words the
	// site gave are all a robot's.
	LastWord *Word
	Target   string
	Checks   Verdict
	RepoRef  string
	Title    string
	Author   string
	URL      string
	Repo     string
	// Owner is the owner in whose list the item stood, empty where only a
	// list across the site held it.
	Owner     string
	Head      string
	Kind      Kind
	Labels    []string
	RepoID    int64
	Number    int
	Comments  int
	Why       Why
	Robot     Known
	Mergeable Known
	// ChangesRequested is whether a review of the newest commit asks for
	// changes.
	ChangesRequested Known
	// ByQueue is whether a merge queue or a train merges it, and Queued whether it
	// stands in one.
	ByQueue Known
	Queued  Known
	Draft   bool
}

// Address is where an item is on its site. The repository stands by the way
// the library addresses it, since not every list tells its number.
type Address struct {
	Repo   string
	Kind   Kind
	Number int
}

// Address is it's.
func (it *Item) Address() Address { return Address{Repo: it.RepoRef, Kind: it.Kind, Number: it.Number} }

// Held is an item as one connection knows it. Item.Why is what keeps it for
// this connection.
type Held struct {
	// Asked is when the request was sent whose answer the item is.
	Asked time.Time
	// Lost is since when the site does not show the item although nothing says
	// that it ended, zero while it does.
	Lost time.Time
	Item Item
	// Hidden is a lost item whose whole repository does not answer this
	// account. One that is lost otherwise could not be asked for.
	Hidden bool
	// Quiet is an item no list held before that was ever read whole: what
	// waits on it was there before the app looked, so it is not news.
	Quiet bool
}

// Trigger is what started a run, where it matters who may start one.
type Trigger string

// The Trigger members. TriggerOther is a start of the repository itself that the site
// names otherwise, or not at all.
const (
	TriggerOther       Trigger = "other"
	TriggerPush        Trigger = "push"
	TriggerSchedule    Trigger = "schedule"
	TriggerManual      Trigger = "manual"
	TriggerPullRequest Trigger = "pull_request"
	TriggerMergeQueue  Trigger = "merge_queue"
)

// Run is one run of a workflow as its site tells it.
type Run struct {
	Created time.Time
	// Started is the start of its latest attempt, Created where the site
	// tells none.
	Started time.Time
	// Workflow names the workflow the run belongs to: its file, or its name
	// where the site tells no file.
	Workflow string
	Name     string
	Branch   string
	Head     string
	URL      string
	Trigger  Trigger
	// Number is the run's place in its repository's own counting, 0 where the site has none.
	Number int64
	// Verdict is VerdictPending while the run has not ended.
	Verdict Verdict
	// Took is how long the latest attempt ran, zero where the site does not say.
	Took   time.Duration
	RepoID int64
	ID     int64
	// Waiting is a run that goes on only after a person did something, so not
	// one that waits for a timer.
	Waiting bool
}

// Own reports a start of the repository itself, and not for a proposal or in a queue, so
// that how it ended says how the branch stands.
func (t Trigger) Own() bool { return t != TriggerPullRequest && t != TriggerMergeQueue }

// versionTag is a branch or tag name in the form of a version: a site names
// both alike in a run.
var versionTag = regexp.MustCompile(`^v?\d+\.\d+\.\d+([-+.][0-9A-Za-z.+-]+)?$`)

// Version reports a run for a branch or tag named as a version.
func (r *Run) Version() bool { return versionTag.MatchString(r.Branch) }

// WorkflowState is whether a workflow runs.
type WorkflowState string

// The WorkflowState members. WorkflowOffFork is one of a fork, which stays off until a
// person switches it on, and WorkflowOther one in a state the site added later.
const (
	WorkflowOn            WorkflowState = "on"
	WorkflowOffInactivity WorkflowState = "off_inactivity"
	WorkflowDeleted       WorkflowState = "deleted"
	WorkflowOffByPerson   WorkflowState = "off_by_person"
	WorkflowOffFork       WorkflowState = "off_fork"
	WorkflowOther         WorkflowState = "other"
)

// Workflow is one workflow definition of a repository.
type Workflow struct {
	// OffSince is since when the app knows that the site switched it off, zero
	// for one that was off before the app first looked, and
	// for one that runs.
	OffSince time.Time
	Path     string
	Name     string
	URL      string
	State    WorkflowState
	RepoID   int64
	ID       int64
}

// Pool is one limit that a site keeps for an account.
type Pool struct {
	Site    string
	Name    string
	Kind    int
	Account int64
}

func (p Pool) String() string {
	return fmt.Sprintf("%s %d %d %s", p.Site, p.Kind, p.Account, p.Name)
}

// Usage is what forge-scout itself took of a pool in one minute, counted since
// 1970.
type Usage struct {
	Pool   Pool
	Minute int64
	Calls  int
}
