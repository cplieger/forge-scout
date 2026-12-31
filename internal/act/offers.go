package act

import (
	"context"
	"errors"
	"strconv"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/view"
	"github.com/cplieger/go/httpwire"
)

// Acts is how it stands with what the caller wants to do with the thing of kind with id. What
// it refuses is what the calls would answer before they ask the site.
func (s *Service) Acts(ctx context.Context, kind string, id view.ID) (stand view.Stand) {
	t, err := s.stands(ctx, kind, string(id), &stand)
	if err != nil {
		stand.No = s.whyTo(ctx, err)
		stand.NoCancel = stand.No
		return stand
	}
	stand.No = s.whyTo(ctx, s.Store.UnderWay(ctx, &keep.Action{Target: t}))
	stand.NoCancel = s.whyTo(ctx, s.Store.UnderWay(ctx, &keep.Action{What: cancelName, Target: t}))
	return stand
}

// stands finds the thing and who would act on it, and fills stand with what is known of both.
func (s *Service) stands(ctx context.Context, kind, id string, stand *view.Stand) (t keep.Target, _ error) {
	t, it, err := s.target(ctx, kind, id)
	if err != nil {
		return t, err
	}
	stand.Repo = t.Repo
	var item *forge.Address
	if it != nil {
		item = new(it.Address())
		stand.Failed, err = s.failed(ctx, &t, it.Head)
		if err != nil {
			return t, err
		}
	}
	person, _ := s.Caller(ctx)
	by, err := s.Store.Actor(ctx, person, t.Site, t.Repo.ForgeID, item)
	if err != nil {
		return t, err
	}
	if closed := s.Ready(&by); closed != nil {
		return t, refusal(closed)
	}
	stand.MayWrite, err = s.Store.MayWrite(ctx, by.ID, t.Repo.ForgeID)
	return t, err
}

// failed says whether a run is known to have failed on the commit head.
func (s *Service) failed(ctx context.Context, t *keep.Target, head string) (bool, error) {
	if head == "" {
		return false, nil
	}
	runs, err := s.Store.FailedRuns(ctx, t.Site, t.Repo.ForgeID, head)
	return len(runs) > 0, err
}

// target is the open item, the run or the workflow with id, with the item itself.
func (s *Service) target(ctx context.Context, kind, id string) (t keep.Target, item *forge.Item, _ error) {
	site, repository, number, err := at(id)
	if err != nil {
		return t, nil, err
	}
	find := s.Store.WorkflowAt
	switch kind {
	case keep.TargetRun:
		find = s.Store.RunAt
	case keep.TargetWorkflow:
	default:
		person, _ := s.Caller(ctx)
		it, _, failed := s.Store.ItemAt(ctx, person, site, repository, forge.Kind(kind), number)
		if failed != nil {
			return t, nil, failed
		}
		repo, unknown := s.Store.RepositoryAt(ctx, site, it.RepoID)
		if unknown != nil {
			repo = repoOf(&it) // somebody else's repository is not among the stored ones
		}
		return keep.Target{Site: site, Kind: kind, ID: number, Repo: repo}, &it, nil
	}
	of, err := strconv.ParseInt(repository, 10, 64)
	if err != nil {
		return t, nil, keep.ErrNoTarget
	}
	t, err = find(ctx, site, of, number)
	return t, nil, err
}

// ActionOffers is what can be done about an action that was done here.
type ActionOffers struct {
	ReopenPull  httpwire.Offer[httpwire.None] `offer:"pulls.reopen"`
	ReopenIssue httpwire.Offer[httpwire.None] `offer:"issues.reopen"`
}

// offers is what the caller can do about a: open again what it closed.
func (s *Service) offers(ctx context.Context, a *keep.Action) (httpwire.Offers[ActionOffers], error) {
	closed := map[string]error{}
	if a.What == closingPull || a.What == closingIssue {
		closed[a.What] = s.closedBy(ctx, a)
	}
	may := func(what string) httpwire.Offer[httpwire.None] {
		err, is := closed[what]
		if !is {
			err = httpwire.ErrNotOffered
		}
		return httpwire.OfferOf(httpwire.None{}, err)
	}
	return httpwire.OffersOf(ctx, ActionOffers{ReopenPull: may(closingPull), ReopenIssue: may(closingIssue)})
}

// closedBy is nil where a is what closed its item last, and the caller can open that again.
func (s *Service) closedBy(ctx context.Context, a *keep.Action) error {
	if a.Result != keep.Done && a.Result != keep.Unknown {
		return httpwire.ErrNotOffered
	}
	id := idOf(&a.Target)
	if _, _, err := s.target(ctx, a.Kind, id); err == nil {
		return httpwire.ErrNotOffered // it is open
	}
	was, by, err := s.closed(ctx, forge.Kind(a.Kind), id)
	if errors.Is(err, keep.ErrNoTarget) || err == nil && was.Number != a.Number {
		return httpwire.ErrNotOffered // it is not to be found any more, or was closed once more
	}
	if person, _ := s.Caller(ctx); err == nil && by.Person != person && !by.Shared {
		_, err = s.Store.Actor(ctx, person, by.Site, was.Repo.ForgeID, nil)
	}
	if err == nil {
		err = s.Store.UnderWay(ctx, &keep.Action{What: a.What, Target: was.Target})
	}
	return s.whyTo(ctx, err)
}
