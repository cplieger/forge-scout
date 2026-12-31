package view

import (
	"context"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/go/httpwire"
)

// Stand is how it stands with what a caller wants to do with a thing.
type Stand struct {
	// No is why nothing can be done with it now, as the calls would answer, and NoCancel why
	// a merge that waits there cannot be taken back.
	No, NoCancel error
	Repo         forge.Repo
	// MayWrite is whether the account that would do it may write in the repository.
	MayWrite forge.Known
	// Failed says that a run is known to have failed on the commit of a pull request.
	Failed bool
}

// Act is what an action takes that takes nothing more.
type Act struct {
	// MayWrite is whether the account it would go out under may write in the repository, as
	// far as forge-scout knows. With no the site refuses it, except for the author of an item,
	// who may close it. unknown asks the site first.
	MayWrite Known `json:"may_write"`
}

// MergeOffer is what a merge takes.
type MergeOffer struct {
	MayWrite Known `json:"may_write"`
	// ByQueue is yes where path has to be queue.
	ByQueue Known `json:"by_queue"`
	// Methods are those to choose from, empty where nobody knows.
	Methods Methods `json:"methods"`
}

// PullOffers is what can be done with a pull request.
type PullOffers struct {
	Merge           httpwire.Offer[MergeOffer] `offer:"pulls.merge"`
	Arm             httpwire.Offer[MergeOffer] `offer:"pulls.arm"`
	CancelAutoMerge httpwire.Offer[Act]        `offer:"pulls.cancel_auto_merge"`
	Close           httpwire.Offer[Act]        `offer:"pulls.close"`
	Labels          httpwire.Offer[Act]        `offer:"pulls.labels"`
	RerunFailed     httpwire.Offer[Act]        `offer:"pulls.rerun_failed"`
}

// IssueOffers is what can be done with an issue.
type IssueOffers struct {
	Close  httpwire.Offer[Act] `offer:"issues.close"`
	Labels httpwire.Offer[Act] `offer:"issues.labels"`
}

// RunOffers is what can be done with a run.
type RunOffers struct {
	RerunFailed httpwire.Offer[Act] `offer:"runs.rerun_failed"`
}

// WorkflowOffers is what can be done with a workflow.
type WorkflowOffers struct {
	Enable httpwire.Offer[Act] `offer:"workflows.enable"`
}

// Acts answers how it stands with the thing of kind with id.
type Acts func(ctx context.Context, kind string, id ID) Stand

// PullOffersOf is what the caller can do with the open pull request id.
func (of Acts) PullOffersOf(ctx context.Context, id ID, checks Result, byQueue Known) (httpwire.Offers[PullOffers], error) {
	stand := of(ctx, string(forge.KindPullRequest), id)
	act := Act{MayWrite: KnownOf(stand.MayWrite)}
	merge := httpwire.OfferOf(MergeOffer{MayWrite: act.MayWrite, ByQueue: byQueue, Methods: MethodsOf(&stand.Repo)}, stand.No)
	again := stand.No
	if checks != ResultOf(forge.VerdictFailing) && !stand.Failed {
		again = httpwire.ErrNotOffered
	}
	return httpwire.OffersOf(ctx, PullOffers{
		Merge: merge, Arm: merge, CancelAutoMerge: httpwire.OfferOf(act, stand.NoCancel),
		Close: httpwire.OfferOf(act, stand.No), Labels: httpwire.OfferOf(act, stand.No), RerunFailed: httpwire.OfferOf(act, again),
	})
}

// IssueOffersOf is what the caller can do with the open issue id.
func (of Acts) IssueOffersOf(ctx context.Context, id ID) (httpwire.Offers[IssueOffers], error) {
	stand := of(ctx, string(forge.KindIssue), id)
	act := httpwire.OfferOf(Act{MayWrite: KnownOf(stand.MayWrite)}, stand.No)
	return httpwire.OffersOf(ctx, IssueOffers{Close: act, Labels: act})
}

func (v *View) offerPull(ctx context.Context, r *Pull) (err error) {
	r.Offers, err = v.Acts.PullOffersOf(ctx, r.ID, r.Checks, r.ByQueue)
	return err
}

func (v *View) offerIssue(ctx context.Context, r *Issue) (err error) {
	r.Offers, err = v.Acts.IssueOffersOf(ctx, r.ID)
	return err
}

func (v *View) offerRun(ctx context.Context, r *Run) (err error) {
	r.Offers, err = httpwire.OffersOf(ctx, RunOffers{RerunFailed: v.where(ctx, r.Result == ResultOf(forge.VerdictFailing), keep.TargetRun, r.ID)})
	return err
}

func (v *View) offerWorkflow(ctx context.Context, r *Workflow) (err error) {
	off := r.State == Switch(forge.WorkflowOffInactivity) || r.State == Switch(forge.WorkflowOffByPerson) || r.State == Switch(forge.WorkflowOffFork)
	r.Offers, err = httpwire.OffersOf(ctx, WorkflowOffers{Enable: v.where(ctx, off, keep.TargetWorkflow, r.ID)})
	return err
}

// where is the one call on the thing of kind with id, which is offered only with some.
func (v *View) where(ctx context.Context, some bool, kind string, id ID) httpwire.Offer[Act] {
	if !some {
		return httpwire.OfferOf(Act{}, httpwire.ErrNotOffered)
	}
	stand := v.Acts(ctx, kind, id)
	return httpwire.OfferOf(Act{MayWrite: KnownOf(stand.MayWrite)}, stand.No)
}

// withOffers fills in what can be done with each row of l, where a call asks for it.
func withOffers[R any](ctx context.Context, wanted bool, offer func(context.Context, *R) error) func(httpwire.List[R], error) (httpwire.List[R], error) {
	return func(l httpwire.List[R], err error) (httpwire.List[R], error) {
		for i := range l.Items {
			if err == nil && wanted {
				err = offer(ctx, &l.Items[i])
			}
		}
		return l, err
	}
}
