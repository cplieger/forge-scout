package wire

import (
	"time"

	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
)

// ItemRef names the item a Needs you row or an action-log row is about.
type ItemRef struct {
	Owner  OwnerRef `json:"owner"`
	ID     ID       `json:"id"`
	Repo   RepoPath `json:"repo"`
	Title  Text     `json:"title"`
	WebURL URL      `json:"web_url"`
	// Number is null on a workflow.
	Number *Number  `json:"number"`
	Kind   ItemKind `json:"kind"`
}

// Need is one waiting reason of an item.
type Need struct {
	// Unresolved is the act the item waits on, or null.
	Unresolved *Unresolved `json:"unresolved"`
	Item       ItemRef     `json:"item"`
	Offers     Offers      `json:"offers"`
	Reason     Reason      `json:"reason"`
}

// NeedsQuery is needs.list's query.
type NeedsQuery struct {
	// New keeps only reasons raised since the person last left Needs you.
	New  *bool     `json:"new,omitempty"`
	Band Bands     `json:"band,omitempty"`
	Kind ItemKinds `json:"kind,omitempty"`
	ItemFilters
	httpwire.Page
}

// BandCounts counts the waiting reasons by band.
type BandCounts struct {
	Broken chartdata.Count `json:"broken"`
	Decide chartdata.Count `json:"decide"`
	Stale  chartdata.Count `json:"stale"`
}

// NeedsList is needs.list's answer: one row per reason, by band, then
// oldest since first, then item and code. Its total counts reasons, not
// items, and its facets are band, kind and owner.
type NeedsList struct {
	// RaisedHead is the newest raised_at this read could see, which
	// attention.seen sends back.
	RaisedHead time.Time `json:"raised_head"`
	// SeenAt is when the person last left Needs you; null before the
	// first time.
	SeenAt *time.Time `json:"seen_at"`
	Counts BandCounts `json:"counts"`
	ListMeta
	httpwire.List[Need]
	NewCount Tally `json:"new_count"`
	// Primed is false until the first whole read of every connection.
	Primed bool `json:"primed"`
}

// OpenCounts counts a repository's or an owner's open items.
type OpenCounts struct {
	PullRequests chartdata.Count `json:"pull_requests"`
	Issues       chartdata.Count `json:"issues"`
}

// Family is a signal family a connection reads: items (pull requests and
// issues), runs, repositories, alerts, workflows or labels.
type Family string

// The families.
const (
	FamilyItems        Family = "items"
	FamilyRuns         Family = "runs"
	FamilyRepositories Family = "repositories"
	FamilyAlerts       Family = "alerts"
	FamilyWorkflows    Family = "workflows"
	FamilyLabels       Family = "labels"
)

// Values lists the families.
func (Family) Values() []string {
	return []string{string(FamilyItems), string(FamilyRuns), string(FamilyRepositories), string(FamilyAlerts), string(FamilyWorkflows), string(FamilyLabels)}
}

// Families lists families.
type Families []Family

// Count bounds the list.
func (Families) Count() (lo, hi int) { return 0, 6 }

// Repository is a repository row.
type Repository struct {
	Owner OwnerRef `json:"owner"`
	ID    ID       `json:"id"`
	// Path is the repository's current path, updated by forge id after a
	// rename or a transfer.
	Path   RepoPath   `json:"path"`
	WebURL URL        `json:"web_url"`
	Open   OpenCounts `json:"open"`
	// Unsupported are the families the token cannot read here.
	Unsupported Families `json:"unsupported"`
	Offers      Offers   `json:"offers"`
}

// RepositoryQuery is repositories.list's query; q searches the path.
type RepositoryQuery struct {
	Owner Owners  `json:"owner,omitempty"`
	Q     *Search `json:"q,omitempty"`
	httpwire.Page
}

// RepositoryList is repositories.list's answer; its facet is owner.
type RepositoryList struct {
	ListMeta
	httpwire.List[Repository]
}

// Label is one label of a repository.
type Label struct {
	Name        LabelName `json:"name"`
	Description Text      `json:"description"`
	// Color is the label's hex color with no '#', as the forge gives it.
	Color Text `json:"color"`
}

// LabelQuery is labels.list's query.
type LabelQuery struct {
	httpwire.Page
}

// LabelList is labels.list's answer.
type LabelList struct {
	httpwire.List[Label]
}

// Product is a forge product: github, gitlab, gitea or forgejo.
type Product string

// The products.
const (
	ProductGitHub  Product = "github"
	ProductGitLab  Product = "gitlab"
	ProductGitea   Product = "gitea"
	ProductForgejo Product = "forgejo"
)

// Values lists the products.
func (Product) Values() []string {
	return []string{string(ProductGitHub), string(ProductGitLab), string(ProductGitea), string(ProductForgejo)}
}

// ConnectionRef names a connection.
type ConnectionRef struct {
	ID    ConnectionID `json:"id"`
	Name  Text         `json:"name"`
	Forge Product      `json:"forge"`
}

// ConnectionRefs lists connections.
type ConnectionRefs []ConnectionRef

// Count bounds the list.
func (ConnectionRefs) Count() (lo, hi int) { return 0, 64 }

// Conditions lists conditions, each its code with its level, since and
// typed facts; the client words each code.
type Conditions []health.Condition

// Count bounds the list.
func (Conditions) Count() (lo, hi int) { return 0, 256 }

// OwnerItems counts an owner's open items by kind.
type OwnerItems struct {
	PullRequests chartdata.Count `json:"pull_requests"`
	Issues       chartdata.Count `json:"issues"`
	Workflows    chartdata.Count `json:"workflows"`
	Alerts       chartdata.Count `json:"alerts"`
}

// Owner is an owner listed in Settings.
type Owner struct {
	ID    ID        `json:"id"`
	Login Text      `json:"login"`
	Kind  OwnerKind `json:"kind"`
	// WebURL is null on an owner that never resolved.
	WebURL *URL `json:"web_url"`
	// Connections are every connection listing the owner.
	Connections  ConnectionRefs  `json:"connections"`
	Repositories chartdata.Count `json:"repositories"`
	Open         OwnerItems      `json:"open"`
	// Excluded counts the items its exclusion rules leave out.
	Excluded chartdata.Count `json:"excluded"`
	// Waiting counts the unmuted reasons waiting on its items.
	Waiting    chartdata.Count `json:"waiting"`
	Conditions Conditions      `json:"conditions"`
	// Resolved is false for an owner its forge never resolved.
	Resolved bool `json:"resolved"`
}

// OwnerQuery is owners.list's query.
type OwnerQuery struct {
	httpwire.Page
}

// OwnerList is owners.list's answer.
type OwnerList struct {
	httpwire.List[Owner]
}

// Mute is one muted reason.
type Mute struct {
	MutedAt  time.Time  `json:"muted_at"`
	RaisedAt time.Time  `json:"raised_at"`
	Item     ItemRef    `json:"item"`
	MutedBy  Actor      `json:"muted_by"`
	Code     ReasonCode `json:"code"`
}

// MuteQuery is mutes.list's query.
type MuteQuery struct {
	Reason ReasonCodes `json:"reason,omitempty"`
	Owner  Owners      `json:"owner,omitempty"`
	httpwire.Page
}

// MuteList is mutes.list's answer, newest first.
type MuteList struct {
	httpwire.List[Mute]
}

// Outcome is an action-log row's state: pending (sent, not yet seen),
// unknown (the forge's answer was lost), ok (the forge answered and the
// re-read shows it), observed (a later read showed the effect) or refused.
type Outcome string

// The outcomes.
const (
	OutcomePending  Outcome = "pending"
	OutcomeUnknown  Outcome = "unknown"
	OutcomeOK       Outcome = "ok"
	OutcomeObserved Outcome = "observed"
	OutcomeRefused  Outcome = "refused"
)

// Bytes bounds a Outcome in a query.
func (Outcome) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the outcomes.
func (Outcome) Values() []string {
	return []string{string(OutcomePending), string(OutcomeUnknown), string(OutcomeOK), string(OutcomeObserved), string(OutcomeRefused)}
}

// OutcomeFilter is an outcome filter.
type OutcomeFilter []Outcome

// Count bounds the filter.
func (OutcomeFilter) Count() (lo, hi int) { return 0, 5 }

// Set marks the filter's order and repeats as meaningless.
func (OutcomeFilter) Set() bool { return true }

// ActionRow names an act's row: pulls.merge, pulls.arm,
// pulls.cancel_auto_merge, pulls.close, pulls.reopen, pulls.rerun_failed,
// pulls.labels, issues.close, issues.reopen, issues.labels or
// runs.rerun_failed.
type ActionRow string

// Values lists the act rows.
func (ActionRow) Values() []string {
	return []string{
		"pulls.merge", "pulls.arm", "pulls.cancel_auto_merge", "pulls.close", "pulls.reopen", "pulls.rerun_failed",
		"pulls.labels", "issues.close", "issues.reopen", "issues.labels", "runs.rerun_failed",
	}
}

// WatchEndReason is why an act's watch ended with no effect seen:
// head_moved (the item's head moved past the act's) or state_left (the
// item left the state the act needs).
type WatchEndReason string

// Values lists the watch end reasons.
func (WatchEndReason) Values() []string { return []string{"head_moved", "state_left"} }

// WatchEnded is when and why an act's watch ended.
type WatchEnded struct {
	At     time.Time      `json:"at"`
	Reason WatchEndReason `json:"reason"`
}

// Action is one action-log row.
type Action struct {
	SentAt time.Time `json:"sent_at"`
	// BoundAt is when a forge write's bound ends; null on a row with no
	// forge write.
	BoundAt *time.Time `json:"bound_at"`
	// NextCheckAt is set while a pending or unknown row is inside its
	// bound.
	NextCheckAt *time.Time  `json:"next_check_at"`
	WatchEnded  *WatchEnded `json:"watch_ended"`
	Target      ItemRef     `json:"target"`
	ID          ID          `json:"id"`
	// PathThen is the repository's path when the act ran.
	PathThen RepoPath `json:"path_then"`
	By       Actor    `json:"by"`
	// ByLabel is the key's label as the row recorded it; empty for a
	// session or the admin.
	ByLabel     Text      `json:"by_label"`
	Action      ActionRow `json:"action"`
	Outcome     Outcome   `json:"outcome"`
	BoundPassed bool      `json:"bound_passed"`
	// Blocking is true while the row refuses a further press.
	Blocking bool `json:"blocking"`
}

// Actors is an actor filter.
type Actors []Actor

// Count bounds the filter.
func (Actors) Count() (lo, hi int) { return 0, 50 }

// Set marks the filter's order and repeats as meaningless.
func (Actors) Set() bool { return true }

// ActionQuery is actions.list's query; id answers one row by its id.
type ActionQuery struct {
	ID      *ID           `json:"id,omitempty"`
	Q       *Search       `json:"q,omitempty"`
	Outcome OutcomeFilter `json:"outcome,omitempty"`
	By      Actors        `json:"by,omitempty"`
	Owner   Owners        `json:"owner,omitempty"`
	httpwire.Page
}

// ActionList is actions.list's answer, newest first; its facets are
// outcome, by and owner over the kept rows.
type ActionList struct {
	ListMeta
	httpwire.List[Action]
}
