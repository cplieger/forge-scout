package wire

import (
	"time"

	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/health/v2"
)

// OwnerKind is what an owner is on its forge: user, a person's account;
// org, an organization or a GitLab group; unknown, an owner listed in
// Settings that has not resolved.
type OwnerKind string

// The owner kinds.
const (
	OwnerUser    OwnerKind = "user"
	OwnerOrg     OwnerKind = "org"
	OwnerUnknown OwnerKind = "unknown"
)

// Values lists the owner kinds.
func (OwnerKind) Values() []string {
	return []string{string(OwnerUser), string(OwnerOrg), string(OwnerUnknown)}
}

// OwnerRef names the owner a row sits under.
type OwnerRef struct {
	ID    ID        `json:"id"`
	Login Text      `json:"login"`
	Kind  OwnerKind `json:"kind"`
}

// Owners is the owner filter of every list: owner ids from owners.list,
// any one of which a row's owner must be.
type Owners []ID

// Count bounds the filter.
func (Owners) Count() (lo, hi int) { return 0, 100 }

// Set marks the filter's order and repeats as meaningless.
func (Owners) Set() bool { return true }

// Labels is a label filter: a row carries one of the names, or no label
// for none.
type Labels []LabelName

// Count bounds the filter.
func (Labels) Count() (lo, hi int) { return 0, 50 }

// Set marks the filter's order and repeats as meaningless.
func (Labels) Set() bool { return true }

// OfferAction is an act the server's stored facts allow on a row now:
// merge, arm (merge when checks pass), cancel_auto_merge, close, reopen,
// rerun_failed, labels (change labels), mute, unmute or refresh.
type OfferAction string

// The offered acts.
const (
	OfferMerge           OfferAction = "merge"
	OfferArm             OfferAction = "arm"
	OfferCancelAutoMerge OfferAction = "cancel_auto_merge"
	OfferClose           OfferAction = "close"
	OfferReopen          OfferAction = "reopen"
	OfferRerunFailed     OfferAction = "rerun_failed"
	OfferLabels          OfferAction = "labels"
	OfferMute            OfferAction = "mute"
	OfferUnmute          OfferAction = "unmute"
	OfferRefresh         OfferAction = "refresh"
)

// Values lists the offered acts.
func (OfferAction) Values() []string {
	return []string{
		string(OfferMerge), string(OfferArm), string(OfferCancelAutoMerge), string(OfferClose), string(OfferReopen),
		string(OfferRerunFailed), string(OfferLabels), string(OfferMute), string(OfferUnmute), string(OfferRefresh),
	}
}

// MergeMethod is how a merge lands: merge, a merge commit; squash, one
// squashed commit; rebase, the commits rebased onto the base.
type MergeMethod string

// The merge methods.
const (
	MethodMerge  MergeMethod = "merge"
	MethodSquash MergeMethod = "squash"
	MethodRebase MergeMethod = "rebase"
)

// Values lists the merge methods.
func (MergeMethod) Values() []string {
	return []string{string(MethodMerge), string(MethodSquash), string(MethodRebase)}
}

// MergeMethods lists the methods a merge may name.
type MergeMethods []MergeMethod

// Count bounds the list.
func (MergeMethods) Count() (lo, hi int) { return 0, 3 }

// Offer is one act a row offers. The screens draw controls from offers
// and never decide them, so a program sees the controls a screen draws.
type Offer struct {
	Action OfferAction `json:"action"`
	// Blocked is the refusal code the act meets now; absent when the act
	// is offered.
	Blocked errcode.Code `json:"blocked,omitempty"`
	// Methods are the merge methods a merge may name; absent where the
	// queue or the forge picks the method.
	Methods MergeMethods `json:"methods,omitempty"`
	// Queue is true where a merge goes through a merge queue or train.
	Queue bool `json:"queue,omitempty"`
}

// Offers lists a row's acts.
type Offers []Offer

// Count bounds the list.
func (Offers) Count() (lo, hi int) { return 0, 16 }

// ActedRow is a row whose press takes the item's unresolved slot:
// pulls.merge, pulls.arm, pulls.cancel_auto_merge, pulls.rerun_failed or
// runs.rerun_failed.
type ActedRow string

// The rows a pending act can name.
const (
	ActedMerge           ActedRow = "pulls.merge"
	ActedArm             ActedRow = "pulls.arm"
	ActedCancelAutoMerge ActedRow = "pulls.cancel_auto_merge"
	ActedRerunChecks     ActedRow = "pulls.rerun_failed"
	ActedRerunRun        ActedRow = "runs.rerun_failed"
)

// Values lists the rows a pending act can name.
func (ActedRow) Values() []string {
	return []string{string(ActedMerge), string(ActedArm), string(ActedCancelAutoMerge), string(ActedRerunChecks), string(ActedRerunRun)}
}

// WaitingFor is the effect an act waits to see on its forge: merged,
// queued (in a merge queue or train), armed (set to merge when checks
// pass), disarmed, or rerun_running.
type WaitingFor string

// The awaited effects.
const (
	WaitMerged       WaitingFor = "merged"
	WaitQueued       WaitingFor = "queued"
	WaitArmed        WaitingFor = "armed"
	WaitDisarmed     WaitingFor = "disarmed"
	WaitRerunRunning WaitingFor = "rerun_running"
)

// Values lists the awaited effects.
func (WaitingFor) Values() []string {
	return []string{string(WaitMerged), string(WaitQueued), string(WaitArmed), string(WaitDisarmed), string(WaitRerunRunning)}
}

// Actor is who pressed an act: you, key:<key id> or admin.
type Actor string

// Bytes bounds an actor.
func (Actor) Bytes() (lo, hi int) { return 1, 64 }

// Unresolved is an item's newest act that takes the item's slot while
// its action-log row is pending or unknown: the waiting line every tab
// draws.
type Unresolved struct {
	SentAt time.Time `json:"sent_at"`
	// NextCheckAt is the next read of the item's repository; null while
	// its connection is held or stopped.
	NextCheckAt *time.Time `json:"next_check_at"`
	// BoundAt is when the act's bound ends: two whole read cycles after
	// the write.
	BoundAt    time.Time  `json:"bound_at"`
	ActionID   ID         `json:"action_id"`
	Action     ActedRow   `json:"action"`
	By         Actor      `json:"by"`
	WaitingFor WaitingFor `json:"waiting_for"`
	// Blocking is true until the bound passes; while it is, a further
	// press of an act that takes the slot is refused.
	Blocking bool `json:"blocking"`
}

// ItemKind is what an item is: pull_request, issue, workflow or alert (a
// code-scanning alert).
type ItemKind string

// The item kinds.
const (
	KindPullRequest ItemKind = "pull_request"
	KindIssue       ItemKind = "issue"
	KindWorkflow    ItemKind = "workflow"
	KindAlert       ItemKind = "alert"
)

// Bytes bounds a ItemKind in a query.
func (ItemKind) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the item kinds.
func (ItemKind) Values() []string {
	return []string{string(KindPullRequest), string(KindIssue), string(KindWorkflow), string(KindAlert)}
}

// ItemKinds is a kind filter.
type ItemKinds []ItemKind

// Count bounds the filter.
func (ItemKinds) Count() (lo, hi int) { return 0, 4 }

// Set marks the filter's order and repeats as meaningless.
func (ItemKinds) Set() bool { return true }

// ReasonCode is why an item waits on the person: workflow_failing, the
// newest judged run on the default branch failed; alert_severe, a
// critical or high code-scanning alert; pr_checks_failing, a pull
// request's checks fail on its head; pr_ready, a pull request is ready to
// merge; from_someone_else, an item written by someone else; idle, no
// update for the idle setting's days; workflow_disabled_inactivity, GitHub
// turned off a scheduled workflow for inactivity.
type ReasonCode string

// The reason codes.
const (
	ReasonWorkflowFailing    ReasonCode = "workflow_failing"
	ReasonAlertSevere        ReasonCode = "alert_severe"
	ReasonChecksFailing      ReasonCode = "pr_checks_failing"
	ReasonReady              ReasonCode = "pr_ready"
	ReasonFromSomeoneElse    ReasonCode = "from_someone_else"
	ReasonIdle               ReasonCode = "idle"
	ReasonDisabledInactivity ReasonCode = "workflow_disabled_inactivity"
)

// Bytes bounds a ReasonCode in a query.
func (ReasonCode) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the reason codes.
func (ReasonCode) Values() []string {
	return []string{
		string(ReasonWorkflowFailing), string(ReasonAlertSevere), string(ReasonChecksFailing), string(ReasonReady),
		string(ReasonFromSomeoneElse), string(ReasonIdle), string(ReasonDisabledInactivity),
	}
}

// ReasonCodes is a reason filter.
type ReasonCodes []ReasonCode

// Count bounds the filter.
func (ReasonCodes) Count() (lo, hi int) { return 0, 7 }

// Set marks the filter's order and repeats as meaningless.
func (ReasonCodes) Set() bool { return true }

// Band is a reason's urgency: broken, something is failing; decide, a
// decision waits on the person; stale, something went quiet.
type Band string

// The bands, most urgent first.
const (
	BandBroken Band = "broken"
	BandDecide Band = "decide"
	BandStale  Band = "stale"
)

// Bytes bounds a Band in a query.
func (Band) Bytes() (lo, hi int) { return 1, 64 }

// Values lists the bands, most urgent first.
func (Band) Values() []string {
	return []string{string(BandBroken), string(BandDecide), string(BandStale)}
}

// Bands is a band filter.
type Bands []Band

// Count bounds the filter.
func (Bands) Count() (lo, hi int) { return 0, 3 }

// Set marks the filter's order and repeats as meaningless.
func (Bands) Set() bool { return true }

// Reason is one reason an item holds.
type Reason struct {
	// Since is the forge time the reason has held from, which orders the
	// list.
	Since time.Time `json:"since"`
	// RaisedAt is the commit that put the reason in the index, which a
	// mute sends back.
	RaisedAt time.Time `json:"raised_at"`
	// MutedAt and MutedBy are set on a muted reason.
	MutedAt *time.Time `json:"muted_at,omitempty"`
	MutedBy Actor      `json:"muted_by,omitempty"`
	// Fact is the reason's end fact as this read saw it, which a mute
	// sends back.
	Fact Text `json:"fact"`
	// Facts are the reason's typed facts, such as a failing streak.
	Facts health.Facts `json:"facts,omitempty"`
	Code  ReasonCode   `json:"code"`
	Band  Band         `json:"band"`
	// New is true for a reason raised after the person last left Needs
	// you, and not muted.
	New bool `json:"new"`
	// Baseline is true for a reason the first whole read found.
	Baseline bool `json:"baseline"`
	Muted    bool `json:"muted"`
}

// Reasons lists an item's reasons.
type Reasons []Reason

// Count bounds the list.
func (Reasons) Count() (lo, hi int) { return 0, 7 }

// Facets holds, for each filter group a list's rail shows, the count per
// value of the rows matching every other filter of the query.
type Facets map[string]FacetCounts

// FacetCounts are one filter group's counts by value.
type FacetCounts map[string]chartdata.Count

// ListMeta is the part every item list answer adds beside its items.
type ListMeta struct {
	Facets Facets `json:"facets"`
	// CountState is the read record of the connections behind total, so a
	// page whose source was cut is never shown as whole.
	CountState chartdata.Read `json:"count_state"`
}

// Muted filters rows by whether a reason of theirs is muted: true for
// muted, false for not, absent for both.
type Muted struct {
	Muted *bool `json:"muted,omitempty"`
}
