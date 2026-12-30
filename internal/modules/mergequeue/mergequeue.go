// Package mergequeue reads and joins the merge queues of GitHub and the merge trains of
// GitLab, as one thing.
package mergequeue

import (
	"context"
	"errors"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forgeapi/v3"
	github "github.com/cplieger/forgeapi/v3/github/merge"
	gitlab "github.com/cplieger/forgeapi/v3/gitlab/merge"
)

// Offered reports whether c's site can have queues.
func Offered(c *forgeapi.Client) bool {
	var s forgeapi.Support
	switch c.Caps().Family {
	case forgeapi.FamilyGitHub:
		s, _ = github.Offered(c, github.FeatureQueue)
	case forgeapi.FamilyGitLab:
		s, _ = gitlab.Offered(c, gitlab.FeatureTrain)
	default:
		return false
	}
	return s != forgeapi.SupportNo
}

// Source reads queues for a round.
type Source struct{}

// Places reads where the pull requests of each ask stand. Of is the repository's
// address. A repository that is gone has none of them any more.
func (Source) Places(ctx context.Context, r *sites.Reader, asks []forge.InQueue) []sites.List[forge.Place] {
	return sites.Each(asks, func(a forge.InQueue) sites.List[forge.Place] {
		l := sites.List[forge.Place]{Of: a.Repo.Ref, Asked: time.Now()}
		ref, err := r.Ref(&a.Repo)
		switch {
		case err != nil:
		case ref.Family == forgeapi.FamilyGitHub:
			l.Rows, err = rows(ofGitHub)(github.ListTargets(ctx, r.Client(), ref, a.Repo.ForgeID, a.Numbers))
		default:
			l.Rows, err = rows(ofGitLab)(gitlab.ListTargets(ctx, r.Client(), ref, a.Repo.ForgeID, a.Numbers))
		}
		if fe, ok := errors.AsType[*forgeapi.Error](err); ok && (fe.Kind == forgeapi.KindNotFound || fe.Kind == forgeapi.KindMoved) {
			return l
		}
		if err != nil {
			return sites.Refused[forge.Place](a.Repo.Ref, err)
		}
		return l
	})
}

// rows makes a place of each target of an answer.
func rows[T any](of func(*T) forge.Place) func(forgeapi.Page[T], error) ([]forge.Place, error) {
	return func(p forgeapi.Page[T], err error) (all []forge.Place, _ error) {
		for i := range p.Items {
			all = append(all, of(&p.Items[i]))
		}
		return all, err
	}
}

func ofGitHub(t *github.Target) forge.Place {
	e := &t.Entry
	if e.State == github.EntryNone {
		return forge.Place{Number: t.PR, Merged: t.State == forgeapi.PRStateMerged}
	}
	return forge.Place{
		Number: t.PR, Entered: e.EnqueuedAt, Branch: e.Branch, By: e.Enqueuer, State: forge.PlaceState(e.State.String()),
		Position: max(e.Position, 0), MergesIn: max(e.EstimatedTimeToMerge, 0),
	}
}

func ofGitLab(t *gitlab.Target) forge.Place {
	e := &t.Entry
	if e.State == gitlab.EntryNone {
		return forge.Place{Number: t.PR, Merged: t.State == forgeapi.PRStateMerged}
	}
	return forge.Place{Number: t.PR, Entered: e.EnqueuedAt, Branch: e.Branch, By: e.AddedBy, State: forge.PlaceState(e.State.String()), Position: max(e.Position, 0)}
}

// Merge has it join the queue of its branch, now or once its checks pass.
func Merge(ctx context.Context, r *sites.Reader, it *forge.Item, m *sites.Merge) (sites.Merging, error) {
	ref, err := r.Ref(&forge.Repo{Ref: it.RepoRef, Path: it.Repo})
	if err != nil {
		return sites.Merging{}, err
	}
	if m.WhenGreen && !m.LaterCommits && !r.Pins() {
		return sites.Merging{}, &forgeapi.Error{Kind: forgeapi.KindConflict, Code: sites.ReasonLaterCommits}
	}
	var o outcome
	if ref.Family == forgeapi.FamilyGitLab {
		out, failed := gitlab.Merge(ctx, r.Client(), ref, it.Number, gitlab.Request{HeadSHA: m.Head, BaseRef: m.Target, RepoForgeID: it.RepoID, AutoMerge: m.WhenGreen})
		o, err = outcome{state: out.State.String(), refusal: out.Refusal, observed: out.Observed, own: out.Attributed}, failed
	} else {
		out, failed := github.Merge(ctx, r.Client(), ref, it.Number, github.Request{
			HeadSHA: m.Head, BaseRef: m.Target, RepoForgeID: it.RepoID, Strategy: m.Method, Queue: true, AutoMerge: m.WhenGreen, ArmLatestHead: m.LaterCommits,
		})
		o, err = outcome{state: out.State.String(), refusal: out.Refusal, observed: out.Observed, own: out.Attributed, ticket: out.Ticket}, failed
	}
	switch {
	case err != nil:
		return sites.Merging{}, err
	case o.state == merged && !o.own:
		return sites.Merging{Note: sites.NoteAlready}, nil
	case o.state == armed && !o.own:
		// It waits as somebody set it before, which may be another way.
		return sites.Merging{}, &forgeapi.Error{Kind: forgeapi.KindConflict, Code: forgeapi.CodeAlreadyArmed}
	}
	return o.merging(m.WhenGreen)
}

// Merged asks how such a merge ended whose answer waits, as [sites.Reader.Merged] does.
func Merged(ctx context.Context, r *sites.Reader, repo *forge.Repo, number int, ticket string, whenGreen bool) (sites.Merging, error) {
	still := sites.Merging{Waits: true, Ticket: ticket}
	ref, err := r.Ref(repo)
	if err != nil {
		return still, err
	}
	var o outcome
	if ref.Family == forgeapi.FamilyGitLab {
		out, failed := gitlab.Status(ctx, r.Client(), ref, number, repo.ForgeID)
		o, err = outcome{state: out.State.String(), refusal: out.Refusal, observed: out.Observed}, failed
	} else {
		out, failed := github.Status(ctx, r.Client(), ref, number, repo.ForgeID, forgeapi.MergeTicket(ticket))
		o, err = outcome{state: out.State.String(), refusal: out.Refusal, observed: out.Observed, ticket: out.Ticket}, failed
	}
	if err != nil {
		return still, err
	}
	if o.state == notQueued && o.observed != forgeapi.PRStateClosed {
		return still, nil // the site may show it later
	}
	return o.merging(whenGreen)
}

// The states of an outcome that both packages spell alike.
const (
	merged    = "merged"
	enqueued  = "enqueued"
	armed     = "armed"
	notQueued = "not_queued"
	refused   = "refused"
)

// outcome is what both packages answer.
type outcome struct {
	refusal  *forgeapi.Error
	state    string
	ticket   forgeapi.MergeTicket
	observed forgeapi.PRState
	// own says that the site speaks of this request.
	own bool
}

func (o *outcome) merging(whenGreen bool) (sites.Merging, error) {
	switch o.state {
	case merged:
		return sites.Merging{}, nil
	case enqueued:
		return sites.Merging{Note: sites.NoteQueued}, nil
	case armed:
		return sites.Armed(whenGreen), nil
	case refused:
		return sites.Merging{}, o.refusal
	case notQueued:
		return sites.Merging{}, &forgeapi.Error{Kind: forgeapi.KindNotMergeable, Code: forgeapi.CodeNotMergeable}
	}
	return sites.Merging{Waits: true, Ticket: string(o.ticket)}, nil // accepted, or nobody knows
}
