package sites

import (
	"context"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forgeapi/v3"
)

// Merge is a merge that a person confirmed: of the commit Head into the branch
// Target. The library holds both against the site before it sends anything.
type Merge struct {
	Head, Target string
	// Method is how, "" for the repository's own way.
	Method string
	// ByQueue has it join the merge queue or the train of its branch.
	ByQueue bool
	// WhenGreen merges once everything that the site asks for has passed. Then
	// LaterCommits says that what is pushed until then is merged too, into whatever
	// branch it is meant for by then.
	WhenGreen, LaterCommits bool
}

// Merging is how far a merge is after what the site said. With Waits it ends later, or its answer
// was lost, and [Reader.Merged] asks how. Ticket is the site's own for it, or empty.
type Merging struct {
	Ticket string
	// Note is what else is known of a merge that ended, or empty.
	Note  string
	Waits bool
}

// The notes. The site merges it later, once its checks pass or its queue comes to it;
// or it was merged already, by whomever, or by another account.
const (
	NoteWaitsForChecks = "waits_for_checks"
	NoteQueued         = "queued"
	NoteAlready        = "already_merged"
	NoteByAnother      = "merged_by_another"
)

// ReasonLaterCommits refuses to wait for the checks of one commit at a site that
// merges whatever is the newest by then.
const ReasonLaterCommits = "later_commits"

// methodSquash is the one method that every site knows.
const methodSquash = "squash"

// Merge merges it, or has the site merge it later.
func (r *Reader) Merge(ctx context.Context, it *forge.Item, m *Merge) (Merging, error) {
	ref, err := r.Ref(&forge.Repo{Ref: it.RepoRef, Path: it.Repo})
	if err != nil {
		return Merging{}, err
	}
	if m.WhenGreen && !m.LaterCommits && !r.pins {
		return Merging{}, &forgeapi.Error{Kind: forgeapi.KindConflict, Code: ReasonLaterCommits}
	}
	ask := forgeapi.MergeRequest{RepoForgeID: it.RepoID, HeadSHA: m.Head, BaseRef: m.Target, Strategy: m.Method, AutoMerge: m.WhenGreen, ArmLatestHead: m.LaterCommits}
	if m.Method == methodSquash {
		ask.Strategy, ask.Intent = "", forgeapi.IntentSquash
	}
	out, err := r.c.MergePR(ctx, ref, forgeapi.PRRef{Number: it.Number}, ask)
	switch {
	case err != nil:
		return Merging{}, err
	case out.State == forgeapi.MergeMerged && !out.Attributed:
		return Merging{Note: NoteAlready}, nil
	case out.State == forgeapi.MergeArmed && !out.Attributed:
		// It waits as somebody set it before, which may be another way.
		return Merging{}, &forgeapi.Error{Kind: forgeapi.KindConflict, Code: forgeapi.CodeAlreadyArmed}
	}
	return mergingOf(&out, m.WhenGreen)
}

func mergingOf(out *forgeapi.MergeOutcome, whenGreen bool) (Merging, error) {
	switch out.State {
	case forgeapi.MergeAccepted:
		return Merging{Waits: true, Ticket: string(out.Ticket)}, nil
	case forgeapi.MergeOutcomeUnknown:
		return Merging{Waits: true}, nil
	case forgeapi.MergeRefused:
		return Merging{}, out.Refusal
	case forgeapi.MergeRouted:
		return Merging{Note: NoteQueued}, nil
	case forgeapi.MergeArmed:
		return Armed(whenGreen), nil
	}
	return Merging{}, nil
}

// Armed is a merge that waits for its checks at the site, which is news where it was
// to happen now.
func Armed(whenGreen bool) Merging {
	if whenGreen {
		return Merging{}
	}
	return Merging{Note: NoteWaitsForChecks}
}

// Merged asks how a merge ended whose answer waits. While nobody can say, the answer
// still waits, beside the error where the site did not tell. whenGreen says that it
// was to wait for its checks.
func (r *Reader) Merged(ctx context.Context, repo *forge.Repo, number int, ticket string, whenGreen bool) (Merging, error) {
	still := Merging{Waits: true, Ticket: ticket}
	ref, err := r.Ref(repo)
	if err != nil {
		return still, err
	}
	pr := forgeapi.PRRef{Number: number}
	if ticket != "" {
		out, failed := r.c.MergeResult(ctx, ref, pr, forgeapi.MergeTicket(ticket))
		if failed != nil {
			return still, failed
		}
		return mergingOf(&out, whenGreen)
	}
	st, err := r.c.MergeStatus(ctx, ref, pr, repo.ForgeID)
	switch {
	case err != nil:
		return still, err
	case st.State == forgeapi.PRStateMerged && st.MergedBy != "" && !r.mine(st.MergedBy):
		return Merging{Note: NoteByAnother}, nil
	case st.State == forgeapi.PRStateMerged:
		return Merging{}, nil
	case st.State == forgeapi.PRStateClosed:
		return Merging{}, &forgeapi.Error{Kind: forgeapi.KindNotMergeable, Code: forgeapi.CodeNotMergeable}
	case st.AutoMergeArmed == forgeapi.SupportYes:
		return Armed(whenGreen), nil
	}
	return still, nil
}

// CancelMerge takes a merge back that waits for its checks. Where none waits, that
// is no error.
func (r *Reader) CancelMerge(ctx context.Context, it *forge.Item, head, target string) error {
	ref, err := r.Ref(&forge.Repo{Ref: it.RepoRef, Path: it.Repo})
	if err != nil {
		return err
	}
	return r.c.CancelAutoMerge(ctx, ref, forgeapi.PRRef{Number: it.Number}, forgeapi.CancelRequest{RepoForgeID: it.RepoID, HeadSHA: head, BaseRef: target})
}
