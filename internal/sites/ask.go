package sites

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forgeapi/v3"
)

// ItemAsk is one item asked for by its number, because a list that should hold
// it did not.
type ItemAsk struct {
	Kind   forge.Kind
	Repo   forge.Repo
	Number int
}

// Fate is what a site says of an item asked for by its number.
type Fate string

// The Fate members.
const (
	// FateOpen is an item that is still open: a list lost it, or nothing keeps
	// it for the person any more.
	FateOpen Fate = "open"
	// FateClosed is one that was closed or merged.
	FateClosed Fate = "closed"
	// FateGone is one the site no longer has.
	FateGone Fate = "gone"
	// FateHidden is one whose repository does not answer this account, which
	// a deletion and a lost right look like alike.
	FateHidden Fate = "hidden"
	// FateUnread is a question that got no answer.
	FateUnread Fate = "unread"
)

// Answer is what a site said to one [ItemAsk].
type Answer struct {
	// Asked is when the question was sent.
	Asked time.Time
	Ask   ItemAsk
	Fate  Fate
	// Reason is why nothing was read, for FateUnread alone.
	Reason string
	// Item is the item as it is now, for FateOpen alone. Its Why says only
	// what the item itself tells: who opened it, who is assigned and whose
	// review is asked.
	Item forge.Item
}

// Pushes reports whether the account may push to repo, which it may never have seen.
func (r *Reader) Pushes(ctx context.Context, repo *forge.Repo) (bool, error) {
	ref, err := r.Ref(repo)
	if err != nil {
		return false, err
	}
	v, err := r.c.ReadRepo(ctx, forgeapi.ByRef(ref))
	if fe, ok := errors.AsType[*forgeapi.Error](err); ok && (fe.Kind == forgeapi.KindNotFound || fe.Kind == forgeapi.KindForbidden) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	push, _ := v.Affordances.Support(forgeapi.CapCanPush)
	return push == forgeapi.SupportYes, nil
}

// PathOf is where the repository with this number of the site's stands now,
// empty where the account sees none.
func (r *Reader) PathOf(ctx context.Context, id int64) (string, error) {
	v, err := r.c.ReadRepo(ctx, forgeapi.ByForgeID(id))
	if fe, ok := errors.AsType[*forgeapi.Error](err); ok && fe.Kind == forgeapi.KindNotFound {
		return "", nil
	}
	return v.Ref.DisplayPath, err
}

// Ask reads each item by its number. A repository that does not answer is
// asked once for all its items.
func (r *Reader) Ask(ctx context.Context, asks []ItemAsk) []Answer {
	byRepo := map[string][]int{}
	var repos []string
	for i := range asks {
		ref := asks[i].Repo.Ref
		if byRepo[ref] == nil {
			repos = append(repos, ref)
		}
		byRepo[ref] = append(byRepo[ref], i)
	}
	out := make([]Answer, len(asks))
	Each(ctx, repos, func(ref string) struct{} {
		q := &repoQuestion{r: r}
		for _, i := range byRepo[ref] {
			out[i] = q.ask(ctx, &asks[i])
		}
		return struct{}{}
	})
	return out
}

// repoQuestion is the questions about one repository's items: what was learned
// for one of them holds for the next.
type repoQuestion struct {
	r *Reader
	// open is the repository's own open items of each kind, read whole once an
	// item was not found.
	open   map[forge.Kind][]int
	hidden bool
}

func (q *repoQuestion) ask(ctx context.Context, a *ItemAsk) Answer {
	out := Answer{Ask: *a, Asked: time.Now()}
	if q.hidden {
		out.Fate = FateHidden
		return out
	}
	ref, err := q.r.Ref(&a.Repo)
	if err != nil {
		out.Fate, out.Reason = FateUnread, Reason(err)
		return out
	}
	open, err := q.r.item(ctx, ref, a, &out.Item)
	fe, _ := errors.AsType[*forgeapi.Error](err)
	switch {
	case err == nil && open:
		out.Fate = FateOpen
	case err == nil:
		out.Fate = FateClosed
	case fe != nil && fe.Code == forgeapi.CodeGone:
		out.Fate = FateGone
	case fe != nil && fe.Kind == forgeapi.KindNotFound:
		out.Fate, out.Reason = q.missing(ctx, ref, a)
	default:
		out.Fate, out.Reason = FateUnread, Reason(err)
	}
	return out
}

// item reads a into it, and reports whether it is open.
func (r *Reader) item(ctx context.Context, ref forgeapi.RepoRef, a *ItemAsk, it *forge.Item) (bool, error) {
	if a.Kind == forge.KindIssue {
		v, err := r.c.ReadIssue(ctx, ref, forgeapi.IssueRef{Number: a.Number}, forgeapi.WithLastWords(true))
		if err != nil {
			return false, err
		}
		*it = r.issueOf(&v, forge.Why{})
		return v.State == forgeapi.IssueStateOpen, stated(v.State != forgeapi.IssueStateUnknown)
	}
	v, err := r.c.ReadPR(ctx, ref, forgeapi.PRRef{Number: a.Number}, forgeapi.WithLastWords(true))
	if err != nil {
		return false, err
	}
	*it = r.pullOf(&v, forge.Why{}, true)
	return v.State == forgeapi.PRStateOpen, stated(v.State != forgeapi.PRStateUnknown)
}

// errNoState is an item whose state the site told in no word we know: that is
// no answer, and never "closed".
var errNoState = errors.New("sites: the item's state is not known")

func stated(known bool) error {
	if known {
		return nil
	}
	return errNoState
}

// missing tells an item the site no longer has from one it does not show: the
// repository has to answer, and its own list of open items, read whole, has
// to lack the item too.
func (q *repoQuestion) missing(ctx context.Context, ref forgeapi.RepoRef, a *ItemAsk) (fate Fate, why string) {
	if q.open == nil {
		_, err := q.r.c.ReadRepo(ctx, forgeapi.ByRef(ref))
		fe, _ := errors.AsType[*forgeapi.Error](err)
		switch {
		case fe != nil && fe.Kind == forgeapi.KindNotFound:
			q.hidden = true
			return FateHidden, ""
		case err != nil:
			return FateUnread, Reason(err)
		}
		q.open = map[forge.Kind][]int{}
	}
	numbers, read := q.open[a.Kind]
	if !read {
		l := q.r.numbers(ctx, ref, a.Kind)
		if !l.Whole() {
			return FateUnread, l.Cut
		}
		numbers = l.Rows
		q.open[a.Kind] = numbers
	}
	if slices.Contains(numbers, a.Number) {
		return FateUnread, "answers_disagree"
	}
	return FateGone, ""
}

// numbers reads the numbers of a repository's open items of one kind.
func (r *Reader) numbers(ctx context.Context, ref forgeapi.RepoRef, kind forge.Kind) List[int] {
	open := forgeapi.WithState(forgeapi.ListStateOpen)
	if kind == forge.KindIssue {
		return Walk(ctx, "", func(v *forgeapi.Issue) int { return v.Ref.Number },
			func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Issue], error) {
				return r.c.ListIssues(ctx, ref, append(opts, open)...)
			})
	}
	return Walk(ctx, "", func(v *forgeapi.PullRequest) int { return v.Ref.Number },
		func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.PullRequest], error) {
			return r.c.ListPRs(ctx, ref, append(opts, open, forgeapi.WithMergeState(false), forgeapi.WithReviews(false))...)
		})
}

// RunAsk is one run asked for by its number.
type RunAsk struct {
	Repo forge.Repo
	ID   int64
}

// RunAnswer is what a site said to one [RunAsk]. Gone is a run the site no
// longer has although its repository answers.
type RunAnswer struct {
	Asked  time.Time
	Reason string
	Run    forge.Run
	Ask    RunAsk
	Gone   bool
}

// AskRuns reads each run by its number.
func (r *Reader) AskRuns(ctx context.Context, asks []RunAsk) []RunAnswer {
	return Each(ctx, asks, func(a RunAsk) RunAnswer {
		out := RunAnswer{Ask: a, Asked: time.Now()}
		ref, err := r.Ref(&a.Repo)
		if err != nil {
			out.Reason = Reason(err)
			return out
		}
		v, err := r.c.ReadRun(ctx, ref, forgeapi.RunRef{ID: a.ID})
		if err == nil {
			out.Run = RunOf(&v, a.Repo.ForgeID)
			return out
		}
		out.Reason = Reason(err)
		if fe, ok := errors.AsType[*forgeapi.Error](err); ok && fe.Kind == forgeapi.KindNotFound {
			_, err = r.c.ReadRepo(ctx, forgeapi.ByRef(ref))
			out.Gone = err == nil
		}
		return out
	})
}

// WorkflowAsk is one workflow whose newest judged run is sought.
type WorkflowAsk struct {
	Repo     forge.Repo
	Workflow forge.Workflow
}

// FindingsAsk is one repository whose open findings of one kind are read.
type FindingsAsk struct {
	Kind forge.FindingKind
	Repo forge.Repo
}
