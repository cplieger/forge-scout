// Package sites reads a site through forgeapi and gives back facts. It is
// told what is known and what is due, and it decides nothing: not what waits,
// not what left, not what is new. It holds nothing between two readings.
package sites

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forgeapi/v3"
)

// maxRows bounds one list, and maxPages one whose pages hold almost nothing.
const (
	maxRows  = 5000
	maxPages = 500
)

// readers is how many repositories are read at a time.
const readers = 4

// Reader reads one connection.
type Reader struct {
	c     *forgeapi.Client
	login string
	id    int64
	// heads is whether the site's long lists name each pull request's commit
	// with its checks and merge state.
	heads bool
	// dated is whether the site gives its runs a date.
	dated bool
	// chooses is whether a merge can name its method. At GitLab the project and the
	// merge request say it.
	chooses bool
	// pins is whether the site drops a merge that waits for its checks when another
	// commit is pushed.
	pins bool
	// Robot reports an account that a person counts as a robot. Nil names none.
	Robot func(login string) bool
}

// NewReader identifies the account c acts as.
func NewReader(ctx context.Context, c *forgeapi.Client) (*Reader, error) {
	me, err := c.Whoami(ctx)
	if err != nil {
		return nil, err
	}
	caps := c.Caps()
	heads, _ := caps.Field(forgeapi.FieldMyPRsHead)
	dated, _ := caps.Field(forgeapi.FieldRunCreatedAt)
	pins, _ := caps.Field(forgeapi.FieldArmPinsHead)
	chooses, _ := caps.Field(forgeapi.FieldMergeStrategy)
	return &Reader{
		c: c, login: me.Login, id: me.ID,
		heads: heads == forgeapi.SupportYes, dated: dated != forgeapi.SupportNo, pins: pins == forgeapi.SupportYes, chooses: chooses != forgeapi.SupportNo,
	}, nil
}

// FamilyOf is the family of the library that a stored kind of site names, and the unknown one
// for a kind that no family has.
func FamilyOf(kind string) forgeapi.Family {
	for f := forgeapi.FamilyUnknown + 1; f.String() != forgeapi.FamilyUnknown.String(); f++ {
		if f.String() == kind {
			return f
		}
	}
	return forgeapi.FamilyUnknown
}

// Login is the account the readings are made as.
func (r *Reader) Login() string { return r.login }

// Pins reports whether the site drops a merge that waits for its checks when another
// commit is pushed.
func (r *Reader) Pins() bool { return r.pins }

// Client is the connection's one client, for a module's own reads.
func (r *Reader) Client() *forgeapi.Client { return r.c }

// Ref is how the library addresses repo.
func (r *Reader) Ref(repo *forge.Repo) (forgeapi.RepoRef, error) {
	return forgeapi.DecodeRepoRef(repo.Ref, r.c.Caps().Family)
}

// List is one list as far as it was read.
type List[T any] struct {
	// Asked is when the first request for it was sent: an answer never
	// overwrites what a later question brought.
	Asked time.Time
	// Of names what the list is of: an owner, a repository's address, or
	// empty for a list across the site.
	Of string
	// Cut is why Rows is not all of it, empty where it was read whole.
	Cut  string
	Rows []T
}

// ItemList is a list of open items with what it answers for.
type ItemList struct {
	// Newest is the newest last update of any item the list told of, by the
	// site's clock.
	Newest time.Time
	// Since is from when on it holds only what changed, zero for a list of all
	// that is open: it says nothing of an item last updated before.
	Since time.Time
	Kind  forge.Kind
	// Repo is the address of the one repository it is of, empty for a list of
	// an owner or across the site.
	Repo string
	List[forge.Item]
	// Ended are the items that a list of changes told of as closed or merged.
	Ended []forge.Address
	// For is what the list keeps each of its items for.
	For forge.Why
}

// told is one row of a list and whether it is open or ended: neither where the
// site told its state in no word we know.
type told struct {
	forge.Item
	open, ended bool
}

// take puts rows into l: the open ones, those that ended, and the newest last
// update of all.
func (l *ItemList) take(rows List[told]) {
	l.Asked, l.Of, l.Cut = rows.Asked, rows.Of, rows.Cut
	for i := range rows.Rows {
		it := &rows.Rows[i].Item
		if it.Updated.After(l.Newest) {
			l.Newest = it.Updated
		}
		switch {
		case rows.Rows[i].open:
			it.Owner = l.Of
			l.Rows = append(l.Rows, *it)
		case rows.Rows[i].ended:
			l.Ended = append(l.Ended, it.Address())
		default:
			l.Cut = cmp.Or(l.Cut, Reason(errNoState))
		}
	}
}

// Refused is a list of which nothing could be read.
func Refused[T any](of string, err error) List[T] {
	return List[T]{Of: of, Asked: time.Now(), Cut: Reason(err)}
}

// Whole reports whether the list was read to its end.
func (l *List[T]) Whole() bool { return l.Cut == "" }

// Walk reads one list to its end, and keeps what it read where it cannot.
func Walk[T, R any](ctx context.Context, of string, fact func(*T) R, fetch func(context.Context, ...forgeapi.ListOption) (forgeapi.Page[T], error)) List[R] {
	l := List[R]{Of: of, Asked: time.Now()}
	var after forgeapi.Cursor
	for range maxPages {
		page, err := fetch(ctx, forgeapi.WithAfter(after))
		if err != nil {
			l.Cut = Reason(err)
			return l
		}
		for i := range page.Items {
			l.Rows = append(l.Rows, fact(&page.Items[i]))
		}
		if p := page.Partial; p != nil && (p.Reason != forgeapi.PartialPaginationCap || page.Next == "") {
			l.Cut = p.Reason.String()
			return l
		}
		if after = page.Next; after == "" {
			return l
		}
		if len(l.Rows) >= maxRows {
			break
		}
	}
	l.Cut = TooManyRows
	return l
}

// ResultWindow is the reason of a list that ended where the site's search does,
// at GitHub after 1,000 rows.
var ResultWindow = forgeapi.PartialResultWindow.String()

// NotProven is the reason of a list that its site did not prove to be whole:
// GitLab's findings below its highest plan and to every fine-grained token.
const NotProven = "not_proven"

// TooManyRows is the reason of a list that holds more than one list may.
const TooManyRows = "too_many_rows"

// HalfUsed is the reason of what was not read because forge-scout had used its
// half of what the site allows.
const HalfUsed = "half_used"

// Reason is err in one word: the library's code, or its kind where the
// failure has no code.
func Reason(err error) string {
	if errors.Is(err, half.ErrUsed) {
		return HalfUsed
	}
	if fe, ok := errors.AsType[*forgeapi.Error](err); ok {
		if fe.Code != "" {
			return fe.Code
		}
		return fe.Kind.String()
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errNoState):
		return "state_unknown"
	}
	return "stopped"
}

// Each runs read for every row of what, a few at a time, and answers the
// results in the order of what.
func Each[T, R any](ctx context.Context, what []T, read func(T) R) []R {
	count, done := begin(ctx, len(what))
	defer done()
	out := make([]R, len(what))
	slots := make(chan struct{}, readers)
	var wg sync.WaitGroup
	for i := range what {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			out[i] = read(what[i])
			count()
		})
	}
	wg.Wait()
	return out
}

// Repositories reads what each owner has.
func (r *Reader) Repositories(ctx context.Context, owners []string) []List[forge.Repo] {
	return Each(ctx, owners, func(owner string) List[forge.Repo] {
		return Walk(ctx, owner, func(v *forgeapi.Repository) forge.Repo { return r.repoOf(v, owner) },
			func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Repository], error) {
				return r.c.ListRepos(ctx, append(opts, forgeapi.WithOwner(owner))...)
			})
	})
}

// Since says from when on a list asks for what changed, zero for all that is
// open.
type Since func(*ItemList) time.Time

func (s Since) of(l *ItemList) time.Time {
	if s == nil {
		return time.Time{}
	}
	return s(l)
}

// Items reads the open pull requests and issues of each owner, and those the
// account opened, is assigned to or is asked to review anywhere on the site.
// Only of its own two it reads who had the last word. The site's long
// lists of some sites name no checks: there the pull requests lack them, and
// [Reader.InRepositories] reads them by repository. With a time in since it
// reads what of a list changed at or after it instead, the items that ended
// among them, which is no whole list.
func (r *Reader) Items(ctx context.Context, owners []string, since Since) []ItemList {
	asks := make([]ItemList, 0, 5+2*len(owners))
	asks = append(asks, ItemList{Kind: forge.KindPullRequest, For: forge.Why{Review: true}})
	add := func(of string, why forge.Why) {
		for _, kind := range []forge.Kind{forge.KindPullRequest, forge.KindIssue} {
			asks = append(asks, ItemList{Kind: kind, For: why, Of: of})
		}
	}
	add("", forge.Why{Opened: true})
	add("", forge.Why{Assigned: true})
	for _, o := range owners {
		add(o, forge.Why{Owner: true})
	}
	return Each(ctx, asks, func(l ItemList) ItemList {
		at := since.of(&l)
		l.Since = at
		if l.Kind == forge.KindIssue {
			l.take(Walk(ctx, l.Of, r.issueTold(l.For),
				func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Issue], error) {
					return r.c.ListMyIssues(ctx, changed(asked(opts, l.Of, l.For), at)...)
				}))
			return l
		}
		l.take(Walk(ctx, l.Of, r.pullTold(l.For, r.heads),
			func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.PullRequest], error) {
				if l.For.Review {
					opts = append(opts, forgeapi.WithReviewRequested(true))
				}
				return r.c.ListMyPRs(ctx, changed(asked(opts, l.Of, l.For), at)...)
			}))
		if l.For.Review && !r.heads {
			r.confirm(ctx, &l)
		}
		return l
	})
}

func (r *Reader) issueTold(why forge.Why) func(*forgeapi.Issue) told {
	return func(v *forgeapi.Issue) told {
		return told{r.issueOf(v, why), v.State == forgeapi.IssueStateOpen, v.State == forgeapi.IssueStateClosed}
	}
}

func (r *Reader) pullTold(why forge.Why, head bool) func(*forgeapi.PullRequest) told {
	return func(v *forgeapi.PullRequest) told {
		return told{r.pullOf(v, why, head), v.State == forgeapi.PRStateOpen, v.State == forgeapi.PRStateClosed || v.State == forgeapi.PRStateMerged}
	}
}

// confirm reads each pull request of a review list by its number, and keeps
// those that still wait for the account's review: GitLab's long list names a
// reviewer who has answered too.
func (r *Reader) confirm(ctx context.Context, l *ItemList) {
	type answer struct {
		err  error
		it   forge.Item
		open bool
	}
	answers := Each(ctx, l.Rows, func(row forge.Item) (a answer) {
		ref, err := r.Ref(&forge.Repo{Ref: row.RepoRef})
		if err != nil {
			return answer{err: err}
		}
		a.open, a.err = r.item(ctx, ref, &ItemAsk{Kind: row.Kind, Number: row.Number}, &a.it)
		return a
	})
	l.Rows = l.Rows[:0]
	for i := range answers {
		switch a := &answers[i]; {
		case a.err != nil:
			l.Cut = cmp.Or(l.Cut, Reason(a.err))
		case a.open && a.it.Why.Review:
			l.Rows = append(l.Rows, a.it)
		}
	}
}

// changed is opts for the items updated at or after since in every state, the
// open ones alone where it is zero.
func changed(opts []forgeapi.ListOption, since time.Time) []forgeapi.ListOption {
	if since.IsZero() {
		return append(opts, forgeapi.WithState(forgeapi.ListStateOpen))
	}
	return append(opts, forgeapi.WithState(forgeapi.ListStateAll), forgeapi.WithUpdatedSince(since))
}

func asked(opts []forgeapi.ListOption, owner string, why forge.Why) []forgeapi.ListOption {
	if owner != "" {
		opts = append(opts, forgeapi.WithOwner(owner))
	}
	if why.Assigned {
		opts = append(opts, forgeapi.WithAssigned(true))
	}
	return append(opts, forgeapi.WithLastWords(why.Opened || why.Assigned))
}

// NeedsPullRequests reports whether the long lists lack what a pull request
// needs to be judged.
func (r *Reader) NeedsPullRequests() bool { return !r.heads }

// InRepositories reads the open items of kind in each repository of an owner
// whose items are all the person's, or what changed of them as [Reader.Items]
// does.
func (r *Reader) InRepositories(ctx context.Context, kind forge.Kind, repos []forge.Repo, since Since) []ItemList {
	return Each(ctx, repos, func(repo forge.Repo) ItemList {
		out := ItemList{Kind: kind, Repo: repo.Ref, For: forge.Why{Owner: true}, Of: repo.Owner}
		ref, err := r.Ref(&repo)
		if err != nil {
			out.List = Refused[forge.Item](repo.Owner, err)
			return out
		}
		at := since.of(&out)
		out.Since = at
		if kind == forge.KindIssue {
			out.take(Walk(ctx, repo.Owner, r.issueTold(out.For),
				func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Issue], error) {
					return r.c.ListIssues(ctx, ref, changed(opts, at)...)
				}))
			return out
		}
		out.take(Walk(ctx, repo.Owner, r.pullTold(out.For, true),
			func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.PullRequest], error) {
				return r.c.ListPRs(ctx, ref, changed(opts, at)...)
			}))
		return out
	})
}

// RunsAsk is one repository whose runs are read from Since on.
type RunsAsk struct {
	Since time.Time
	Repo  forge.Repo
}

// Runs reads the runs created since each ask's time. A repository without
// runs, or whose runs are switched off, has none.
func (r *Reader) Runs(ctx context.Context, asks []RunsAsk) []List[forge.Run] {
	return Each(ctx, asks, func(a RunsAsk) List[forge.Run] {
		ref, err := r.Ref(&a.Repo)
		if err != nil {
			return Refused[forge.Run](a.Repo.Ref, err)
		}
		return Walk(ctx, a.Repo.Ref, func(v *forgeapi.Run) forge.Run { return RunOf(v, a.Repo.ForgeID) },
			func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Run], error) {
				if r.dated {
					opts = append(opts, forgeapi.WithSince(a.Since))
				}
				return r.c.ListRuns(ctx, ref, append(opts, forgeapi.WithWaitReasons(true))...)
			})
	})
}

func (r *Reader) repoOf(v *forgeapi.Repository, owner string) forge.Repo {
	push, _ := v.Affordances.Support(forgeapi.CapCanPush)
	return forge.Repo{
		Path: v.Ref.DisplayPath, Owner: owner, DefaultBranch: v.Affordances.DefaultBranch, URL: v.WebURL, Ref: v.Ref.Encode(),
		ForgeID: v.ForgeID, Archived: v.Archived, Fork: v.Fork, Private: v.Visibility != forgeapi.VisibilityPublic, Push: knownOf(push),
		Methods: r.methods(v.Affordances.MergeStrategies),
	}
}

// methods are those of all that a person can choose, in the site's order.
func (r *Reader) methods(all []string) string {
	if !r.chooses {
		return ""
	}
	return strings.Join(slices.DeleteFunc(slices.Clone(all), func(m string) bool { return !slices.Contains(forge.MergeMethods, m) }), " ")
}

func (r *Reader) issueOf(v *forgeapi.Issue, why forge.Why) forge.Item {
	why.Opened = why.Opened || r.mine(v.Author)
	why.Assigned = why.Assigned || slices.ContainsFunc(v.Assignees, r.mine)
	return forge.Item{
		Kind: forge.KindIssue, Repo: v.Repo.DisplayPath, RepoRef: v.Repo.Encode(), RepoID: v.RepoForgeID, Number: v.Ref.Number, Title: v.Title,
		Author: v.Author, Robot: robotOf(v.Author, v.AuthorKind), URL: v.WebURL, Labels: labelsOf(v.Labels), Comments: v.Comments,
		Created: v.CreatedAt, Updated: v.UpdatedAt, Why: why, LastWord: r.lastWord(v.LastWords, false),
	}
}

// pullOf is v, its checks and merge state read where head is set, and whether
// it waits for the account's review.
func (r *Reader) pullOf(v *forgeapi.PullRequest, why forge.Why, head bool) forge.Item {
	why.Opened = why.Opened || r.mine(v.Author)
	why.Assigned = why.Assigned || slices.ContainsFunc(v.Assignees, r.mine)
	why.Review = why.Review || head && v.ReviewRequested
	it := forge.Item{
		Kind: forge.KindPullRequest, Repo: v.Repo.DisplayPath, RepoRef: v.Repo.Encode(), RepoID: v.RepoForgeID, Number: v.Ref.Number,
		Title: v.Title, Author: v.Author, Robot: robotOf(v.Author, v.AuthorKind), URL: v.WebURL, Labels: labelsOf(v.Labels),
		Comments: max(v.Comments, 0), Created: v.CreatedAt, Updated: v.UpdatedAt, Why: why, Head: v.HeadSHA, Target: v.TargetBranch,
		Draft: v.Draft, LastWord: r.lastWord(v.LastWords, v.LastWordsCut),
	}
	if !head {
		return it
	}
	it.Checks = checksOf(&v.Action, v.Partial)
	it.Mergeable = mergeableOf(&v.Action)
	switch {
	case v.Action.DirectMerge == forgeapi.SupportYes:
		// Nothing but a direct merge leads into its target, so it stands in no
		// queue. Whether it stands in one is the queue's own read.
		it.ByQueue, it.Queued = forge.No, forge.No
	case v.Action.DirectMergeRefusal == forgeapi.CodeQueueRequired:
		it.ByQueue = forge.Yes
	}
	it.ChangesRequested = knownOf(v.Action.ChangesAtHead)
	if n := v.Action.ChangesRequested; it.ChangesRequested == forge.NotKnown && n != forgeapi.CountUnknown {
		// A site that names no commit for a review says at least whether one
		// still stands.
		it.ChangesRequested = forge.KnownOf(n > 0)
	}
	return it
}

func knownOf(s forgeapi.Support) forge.Known {
	switch s {
	case forgeapi.SupportYes:
		return forge.Yes
	case forgeapi.SupportNo:
		return forge.No
	}
	return forge.NotKnown
}

// lastWord is the newest of words no robot wrote, cut saying that a newer one
// can be missing. The site gives ten at most, so ten robots' hide a person's.
func (r *Reader) lastWord(words []forgeapi.Word, cut bool) *forge.Word {
	if words == nil || cut {
		return nil
	}
	for i := range words {
		if robotOf(words[i].Author, words[i].AuthorKind) != forge.Yes && (r.Robot == nil || !r.Robot(words[i].Author)) {
			return &forge.Word{By: words[i].Author, At: words[i].At}
		}
	}
	if len(words) >= 10 {
		return nil
	}
	return &forge.Word{}
}

func (r *Reader) mine(author string) bool { return author != "" && strings.EqualFold(author, r.login) }

// robotOf is whether author is a robot. Sites that keep no such mark leave
// it unknown, but for a name GitHub gives to Apps alone.
func robotOf(author string, kind forgeapi.AccountKind) forge.Known {
	switch kind {
	case forgeapi.AccountKindBot:
		return forge.Yes
	case forgeapi.AccountKindUnknown:
		if strings.HasSuffix(strings.ToLower(author), "[bot]") {
			return forge.Yes
		}
		return forge.NotKnown
	}
	return forge.No
}

// labelsOf is each label's name once, in order: a site tells them in any.
func labelsOf(labels []forgeapi.Label) []string {
	names := make([]string, len(labels))
	for i := range labels {
		names[i] = labels[i].Name
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// checksOf is the checks of a pull request's newest commit. The library says
// "unknown" both for none and for not read: a row it marked was not read.
func checksOf(a *forgeapi.ActionState, p *forgeapi.Partial) forge.Verdict {
	switch {
	case p != nil && p.Reason == forgeapi.PartialForbidden && a.Checks == forgeapi.CheckUnknown:
		return forge.VerdictUnreadable
	case a.Checks == forgeapi.CheckUnknown && a.ChecksTotal == 0 && p == nil:
		return forge.VerdictNone
	}
	return verdictOf(a.Checks)
}

func mergeableOf(a *forgeapi.ActionState) forge.Known {
	switch {
	case a.MergeBlocked != forgeapi.MergeBlockUnknown && a.MergeBlocked != forgeapi.MergeBlockNone, a.Mergeable == forgeapi.SupportNo:
		return forge.No
	case a.Mergeable == forgeapi.SupportYes && a.MergeBlocked == forgeapi.MergeBlockNone:
		return forge.Yes
	}
	return forge.NotKnown
}

func verdictOf(s forgeapi.CheckState) forge.Verdict {
	switch s {
	case forgeapi.CheckPassing:
		return forge.VerdictPassing
	case forgeapi.CheckFailing:
		return forge.VerdictFailing
	case forgeapi.CheckPending:
		return forge.VerdictPending
	case forgeapi.CheckNeutral:
		return forge.VerdictNeutral
	case forgeapi.CheckCancelled:
		return forge.VerdictCancelled
	case forgeapi.CheckSkipped:
		return forge.VerdictSkipped
	}
	return forge.VerdictUnknown
}

// RunOf is v as a fact about repository repo.
func RunOf(v *forgeapi.Run, repo int64) forge.Run {
	out := forge.Run{
		RepoID: repo, ID: v.Ref.ID, Workflow: v.WorkflowPath, Name: v.Name, Branch: v.Branch, Head: v.HeadSHA, URL: v.WebURL, Number: v.Ref.Number,
		Created: v.CreatedAt, Started: v.StartedAt, Trigger: forge.TriggerOther, Verdict: forge.VerdictPending,
	}
	if out.Workflow == "" {
		out.Workflow = v.Name
	}
	if out.Started.IsZero() {
		out.Started = v.CreatedAt
	}
	switch v.Trigger {
	case forgeapi.TriggerPullRequest:
		out.Trigger = forge.TriggerPullRequest
	case forgeapi.TriggerMergeQueue:
		out.Trigger = forge.TriggerMergeQueue
	case forgeapi.TriggerPush:
		out.Trigger = forge.TriggerPush
	case forgeapi.TriggerSchedule:
		out.Trigger = forge.TriggerSchedule
	case forgeapi.TriggerManual:
		out.Trigger = forge.TriggerManual
	}
	switch v.State {
	case forgeapi.RunCompleted:
		out.Verdict, out.Took = verdictOf(v.Conclusion), tookOf(v)
	case forgeapi.RunWaiting:
		out.Waiting = v.WaitingOn != forgeapi.WaitTimer
	case forgeapi.RunUnknown:
		out.Verdict = forge.VerdictUnknown
	}
	return out
}

// tookOf is how long the latest attempt of v ran, which has ended. GitHub tells no
// end, but when it last changed, and that is its end.
func tookOf(v *forgeapi.Run) time.Duration {
	if v.Duration > 0 || v.StartedAt.IsZero() {
		return v.Duration
	}
	return max(0, cmp.Or(v.FinishedAt, v.UpdatedAt).Sub(v.StartedAt))
}
