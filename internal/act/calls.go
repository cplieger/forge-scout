package act

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/view"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire"
)

type none = httpwire.None

const (
	codeTargetUnknown   errcode.Code = "target_unknown"
	codeSiteRefused     errcode.Code = "site_refused"
	codeSiteUnreachable errcode.Code = "site_unreachable"
	codeNothingToDo     errcode.Code = "nothing_to_do"

	codeAccessEnded errcode.Code = "access_ended"
	codeOwnAccount  errcode.Code = "own_account_needed"

	// The calls that ask for the right to merge; armName has a site merge later.
	mergeName  = "pulls.merge"
	armName    = "pulls.arm"
	cancelName = "pulls.cancel_auto_merge"

	closingPull  = "pulls.close"
	closingIssue = "issues.close"
)

// TargetParams names what an action is on, by the id its list has.
type TargetParams struct {
	ID view.ID `json:"id"`
}

// Label is the name of a label.
type Label string

// Bytes bounds a Label.
func (Label) Bytes() (lo, hi int) { return 1, 255 }

// Labels are several.
type Labels []Label

// Count bounds the list.
func (Labels) Count() (lo, hi int) { return 0, 20 }

// LabelsRequest puts labels on an item and takes others off.
type LabelsRequest struct {
	Add    Labels `json:"add"`
	Remove Labels `json:"remove"`
}

// Commit is the name of a commit.
type Commit string

// Bytes bounds a Commit.
func (Commit) Bytes() (lo, hi int) { return 7, 64 }

// Branch is the name of a branch.
type Branch string

// Bytes bounds a Branch.
func (Branch) Bytes() (lo, hi int) { return 1, 1024 }

// MergePath is which way a merge takes.
type MergePath string

// The ways.
const (
	pathDirect MergePath = "direct"
	pathQueue  MergePath = "queue"
)

// Values lists the ways.
func (MergePath) Values() []string { return []string{string(pathDirect), string(pathQueue)} }

func byQueue(p *MergePath) bool { return p != nil && *p == pathQueue }

// MergeRequest says what the person saw and confirmed.
type MergeRequest struct {
	// Method is how, and without it the way the repository is set to.
	Method *view.Method `json:"method,omitempty"`
	// Path is direct where it is left out.
	Path   *MergePath `json:"path,omitempty"`
	Head   Commit     `json:"head"`
	Target Branch     `json:"target"`
}

// ArmRequest is a merge that waits for its checks.
type ArmRequest struct {
	Method *view.Method `json:"method,omitempty"`
	// Path is direct where it is left out.
	Path   *MergePath `json:"path,omitempty"`
	Head   Commit     `json:"head"`
	Target Branch     `json:"target"`
	// LaterCommits says that the person knows what the site merges by then: the newest
	// commit, into the branch it is meant for then.
	LaterCommits bool `json:"later_commits"`
}

// CancelRequest takes such a merge back.
type CancelRequest struct {
	Head   Commit `json:"head"`
	Target Branch `json:"target"`
}

func method(m *view.Method) string {
	if m == nil {
		return ""
	}
	return string(*m)
}

// RerunRequest says which commit's checks the person saw.
type RerunRequest struct {
	Head Commit `json:"head"`
}

// Outcome is how an action ended.
type Outcome string

// Values lists the results.
func (Outcome) Values() []string {
	return []string{string(keep.Pending), string(keep.Done), string(keep.Refused), string(keep.Unknown)}
}

// Action is one entry of the action log.
type Action struct {
	At      time.Time  `json:"at"`
	EndedAt *time.Time `json:"ended_at"`
	ID      view.ID    `json:"id"`
	// What is the name of the call, and Detail what it was given.
	What   view.Text `json:"what"`
	Detail view.Text `json:"detail,omitempty"`
	Who    view.Text `json:"who"`
	Result Outcome   `json:"result"`
	// Reason is why the site refused, a code of the site's library.
	Reason     view.Text         `json:"reason,omitempty"`
	Connection wire.ConnectionID `json:"connection"`
	Site       view.Text         `json:"site"`
	Repository view.Text         `json:"repository"`
	// Target is the id of what it was on.
	Target view.ID   `json:"target"`
	Kind   view.Text `json:"kind"`
	Title  view.Text `json:"title"`
	URL    view.Text `json:"url"`
	// Offers is what can be done about it now: what it closed can be opened again.
	Offers httpwire.Offers[ActionOffers] `json:"offers,omitzero"`
}

// ActionQuery asks for a page of the log.
type ActionQuery struct {
	httpwire.AskOffers
	wire.Query
}

// idOf is the id of what an action was on.
func idOf(t *keep.Target) string {
	repository := strconv.FormatInt(t.Repo.ForgeID, 10)
	if t.Repo.ForgeID == 0 {
		repository = t.Repo.Ref
	}
	return strconv.FormatInt(t.Site, 10) + "." + repository + "." + strconv.FormatInt(t.ID, 10)
}

func doc(a *keep.Action) Action {
	d := Action{
		At: a.Began.UTC(), ID: view.ID(strconv.FormatInt(a.Number, 10)), What: view.Text(a.What), Detail: view.Cut(a.Detail), Who: view.Text(a.Who), Result: Outcome(a.Result), Reason: view.Text(a.Reason),
		Connection: wire.ConnectionID(a.Connection), Site: view.Text(a.Web), Repository: view.Text(a.Repo.Path), Target: view.ID(idOf(&a.Target)),
		Kind: view.Text(a.Kind), Title: view.Cut(a.Title), URL: view.Cut(a.URL),
	}
	if !a.Ended.IsZero() {
		d.EndedAt = new(a.Ended.UTC())
	}
	return d
}

// Calls are the calls of the actions and of their log.
func (s *Service) Calls() *httpwire.Adapter {
	const name = "act"
	a := &httpwire.Adapter{
		Name: name,
		Specs: map[errcode.Code]httpwire.Spec{
			codeTargetUnknown:   {Status: http.StatusNotFound, Remediation: "Read the list again: nothing is open under this id.", NoEffect: true},
			codeSiteRefused:     {Status: http.StatusConflict, Remediation: "Open it at its site to see why: reason has the site's answer in one word.", NoEffect: true},
			codeNothingToDo:     {Status: http.StatusBadRequest, Remediation: "Name a label to add or to remove.", NoEffect: true},
			codeAccessEnded:     {Status: http.StatusForbidden, Remediation: "Sign in again, or ask for the right: it ended while an earlier action was under way.", NoEffect: true},
			codeOwnAccount:      {Status: http.StatusForbidden, Remediation: "Connect your own account at this site, so that it goes out under your name. An account that is for everybody does too.", NoEffect: true},
			codeSiteUnreachable: {Status: http.StatusBadGateway, Remediation: "Try again later: the site did not answer, and nothing was done.", NoEffect: true},
		},
		Owners: []*httpwire.Owner{storewire.Owner()},
		Areas:  []httpwire.Area{{Name: "actions", Description: "What was pressed here, by whom, and how it ended."}},
		Endpoints: []httpwire.Endpoint{{
			Name: "actions.list", Method: http.MethodGet, Path: "/actions", Access: wire.Right(access.RightView), List: true, Adapter: name, Changes: []string{keep.ChangedActions, keep.ChangedPulls, keep.ChangedIssues, keep.ChangedConnections},
			Query: reflect.TypeFor[ActionQuery](), Response: reflect.TypeFor[httpwire.List[Action]](), Summary: "List what was done here",
			Description: "The action log, the newest first: each press with who pressed it, on what, and how it ended. unknown is one whose answer was lost. What somebody did where only their own account sees it stands there for them alone. The settings say for how many days it is kept, 90 at first.",
		}},
		Bindings: []httpwire.Binding{httpwire.Bind("actions.list", s.list)},
	}
	s.reading(a)
	s.jobs(a)
	add := func(right string, e httpwire.Endpoint, b httpwire.Binding) {
		open := map[errcode.Code]httpwire.ReasonSet{codeSiteRefused: {Open: true}, codeSiteUnreachable: {Open: true}}
		e.Method, e.Access, e.Adapter = http.MethodPost, wire.Right(right), name
		e.Params, e.Response, e.Reasons = reflect.TypeFor[TargetParams](), reflect.TypeFor[Action](), open
		e.Codes = append(e.Codes, codeAccessEnded, codeOwnAccount, codeTargetUnknown, codeSiteRefused, codeSiteUnreachable, httpwire.CodeOutcomeUnknown, httpwire.CodeActionUnresolved)
		a.Endpoints, a.Bindings = append(a.Endpoints, e), append(a.Bindings, b)
	}
	for kind, of := range map[forge.Kind]struct{ list, word string }{forge.KindPullRequest: {"pulls", "pull request"}, forge.KindIssue: {"issues", "issue"}} {
		act := func(verb string) (name, path string) { return of.list + "." + verb, "/" + of.list + "/{id}/" + verb }
		closing, path := act("close")
		add(accounts.RightTriage, httpwire.Endpoint{Name: closing, Path: path, Summary: "Close: " + of.word, Description: "Closes the " + of.word + " at its site. " + of.list + ".reopen takes it back."},
			httpwire.Bind(closing, func(ctx context.Context, c httpwire.Call[TargetParams, none, none, none]) (Action, error) {
				return s.answer(ctx)(s.close(ctx, closing, kind, string(c.Params.ID)))
			}))
		opening, path := act("reopen")
		add(accounts.RightTriage, httpwire.Endpoint{Name: opening, Path: path, Summary: "Reopen: " + of.word, Description: "Opens again what was closed from here. It is in the lists after the next round."},
			httpwire.Bind(opening, func(ctx context.Context, c httpwire.Call[TargetParams, none, none, none]) (Action, error) {
				return s.answer(ctx)(s.reopen(ctx, opening, kind, string(c.Params.ID)))
			}))
		labels, path := act("labels")
		add(accounts.RightTriage, httpwire.Endpoint{
			Name: labels, Path: path, Request: reflect.TypeFor[LabelsRequest](), Codes: []errcode.Code{codeNothingToDo}, Summary: "Change the labels: " + of.word,
			Description: "Puts the labels add on the " + of.word + " and takes remove off. A label that its repository does not have is refused.",
		}, httpwire.Bind(labels, func(ctx context.Context, c httpwire.Call[TargetParams, none, LabelsRequest, none]) (Action, error) {
			if len(c.Body.Add)+len(c.Body.Remove) == 0 {
				return Action{}, &httpwire.Error{Code: codeNothingToDo, Message: "no label is named"}
			}
			return s.answer(ctx)(s.label(ctx, labels, kind, string(c.Params.ID), texts(c.Body.Add), texts(c.Body.Remove)))
		}))
	}
	add(accounts.RightTriage, httpwire.Endpoint{
		Name: "pulls.rerun_failed", Path: "/pulls/{id}/rerun-failed", Request: reflect.TypeFor[RerunRequest](), Summary: "Run the failed checks again",
		Description: "Runs what failed on the commit head again, each workflow once. Where the pull request has another commit by now, nothing runs and the reason is stale_head.",
	}, httpwire.Bind("pulls.rerun_failed", func(ctx context.Context, c httpwire.Call[TargetParams, none, RerunRequest, none]) (Action, error) {
		return s.answer(ctx)(s.rerunChecks(ctx, "pulls.rerun_failed", string(c.Params.ID), string(c.Body.Head)))
	}))
	add(accounts.RightTriage, httpwire.Endpoint{Name: "runs.rerun_failed", Path: "/runs/{id}/rerun-failed", Summary: "Run what failed in a run again", Description: "Starts the failed jobs of a run again. Only a run that has ended can be started again."},
		httpwire.Bind("runs.rerun_failed", func(ctx context.Context, c httpwire.Call[TargetParams, none, none, none]) (Action, error) {
			return s.answer(ctx)(s.rerunRun(ctx, "runs.rerun_failed", string(c.Params.ID)))
		}))
	add(accounts.RightTriage, httpwire.Endpoint{Name: "workflows.enable", Path: "/workflows/{id}/enable", Summary: "Switch a workflow on", Description: "Switches on a workflow that GitHub switched off after 60 days without a change, or that a person switched off."},
		httpwire.Bind("workflows.enable", func(ctx context.Context, c httpwire.Call[TargetParams, none, none, none]) (Action, error) {
			return s.answer(ctx)(s.enable(ctx, "workflows.enable", string(c.Params.ID)))
		}))
	add(accounts.RightMerge, httpwire.Endpoint{
		Name: mergeName, Path: "/pulls/{id}/merge", Request: reflect.TypeFor[MergeRequest](), Summary: "Merge a pull request",
		Description: "Merges the commit head into the branch target, as the person saw both. When either is another one by now, nothing is merged and the reason is stale_head or merge_target_changed. Where a repository of GitHub allows several methods (merge_methods), method has to name one, or the reason is strategy_required. At GitLab the project and the merge request say how, and only squash can be named, where they do so anyway. Where by_queue of the pull request is yes, a merge queue or a train merges it: then path has to be queue, or the reason is queue_required, and method stays out, since the queue says how, and the result is done with the reason queued once it stands in line. A site can finish a merge after its answer: then the result is pending, and actions.list says how it ended. Until then every other action on the pull request answers action_unresolved. The result done has a reason where the site merges it later (waits_for_checks at GitLab while a pipeline runs, or queued), or where it was merged before (already_merged).",
	}, httpwire.Bind(mergeName, func(ctx context.Context, c httpwire.Call[TargetParams, none, MergeRequest, none]) (Action, error) {
		return s.answer(ctx)(s.merge(ctx, mergeName, string(c.Params.ID), &sites.Merge{Head: string(c.Body.Head), Target: string(c.Body.Target), Method: method(c.Body.Method), ByQueue: byQueue(c.Body.Path)}))
	}))
	add(accounts.RightMerge, httpwire.Endpoint{
		Name: armName, Path: "/pulls/{id}/arm", Request: reflect.TypeFor[ArmRequest](), Summary: "Merge once the checks pass",
		Description: "Has the site merge it once everything it asks for has passed, or now where nothing is open. With path queue it joins its queue then, and if somebody has taken the queue away by that time, GitHub merges it directly: method says how, where the repository allows several. GitHub, Gitea and Forgejo merge whatever commit is the newest by then, and into another branch if somebody with write access changes the target: there later_commits has to be true, or the reason is later_commits. GitLab drops the merge when somebody pushes. One that waits already is not changed (already_armed). On gitlab.com and on the Enterprise Edition it can be taken back on the page of GitLab alone.",
	}, httpwire.Bind(armName, func(ctx context.Context, c httpwire.Call[TargetParams, none, ArmRequest, none]) (Action, error) {
		return s.answer(ctx)(s.merge(ctx, armName, string(c.Params.ID), &sites.Merge{
			Head: string(c.Body.Head), Target: string(c.Body.Target), Method: method(c.Body.Method), ByQueue: byQueue(c.Body.Path), WhenGreen: true, LaterCommits: c.Body.LaterCommits,
		}))
	}))
	add(accounts.RightMerge, httpwire.Endpoint{
		Name: cancelName, Path: "/pulls/{id}/cancel-auto-merge", Request: reflect.TypeFor[CancelRequest](), Summary: "Take back a merge that waits for its checks",
		Description: "The pull request stays open. Where no merge waits, nothing happens and the result is done.",
	}, httpwire.Bind(cancelName, func(ctx context.Context, c httpwire.Call[TargetParams, none, CancelRequest, none]) (Action, error) {
		return s.answer(ctx)(s.cancelMerge(ctx, cancelName, string(c.Params.ID), string(c.Body.Head), string(c.Body.Target)))
	}))
	return a
}

func (s *Service) list(ctx context.Context, c httpwire.Call[none, ActionQuery, none, none]) (l httpwire.List[Action], err error) {
	person, _ := s.Caller(ctx)
	all, err := s.Store.Actions(ctx, person)
	if err != nil {
		return l, err
	}
	docs := make([]Action, len(all))
	for i := range all {
		docs[i] = doc(&all[i])
	}
	l, err = wire.Short(&c, docs, func(a *Action) string { return string(a.ID) })
	if err != nil || !c.Query.Offers {
		return l, err
	}
	for i := range l.Items {
		at := slices.IndexFunc(docs, func(a Action) bool { return a.ID == l.Items[i].ID })
		if l.Items[i].Offers, err = s.offers(ctx, &all[at]); err != nil {
			return l, err
		}
	}
	return l, nil
}

// answer tells how an action ended.
func (s *Service) answer(ctx context.Context) func(keep.Action, error) (Action, error) {
	return func(a keep.Action, err error) (Action, error) {
		if err != nil {
			return Action{}, s.whyTo(ctx, err)
		}
		d := doc(&a)
		if d.Offers, err = s.offers(context.WithoutCancel(ctx), &a); err != nil {
			s.Logger.Warn("act.offers.unread", "action", a.Number, "error", err) // it has been done all the same
		}
		return d, nil
	}
}

// whyTo is err as a call says it to the caller, who hears nothing of an action that only
// somebody else sees but that one is under way.
func (s *Service) whyTo(ctx context.Context, err error) error {
	if e, ok := errors.AsType[*keep.UnderWayError](err); ok && e.Person != 0 {
		if person, _ := s.Caller(ctx); person != e.Person {
			return &httpwire.Error{Code: codeSiteUnreachable, Reason: busy, Message: "an earlier action still runs"}
		}
	}
	return toldWhy(err)
}

// toldWhy is err as a call says it.
func toldWhy(err error) error {
	if e, ok := errors.AsType[*keep.UnderWayError](err); ok {
		return &httpwire.Error{
			Code: httpwire.CodeActionUnresolved, Message: "nobody knows yet how an earlier action on this ended",
			Detail: httpwire.ActionUnresolved{ActionID: strconv.FormatInt(e.Number, 10), Since: e.Began},
		}
	}
	switch {
	case errors.Is(err, errAccessEnded):
		return &httpwire.Error{Code: codeAccessEnded, Message: "you may no longer do that"}
	case errors.Is(err, errAccounts):
		return &httpwire.Error{Code: httpwire.CodeAccountsUnavailable, Message: "the accounts cannot be read"}
	case errors.Is(err, keep.ErrNoTarget), errors.Is(err, keep.ErrNoConnection):
		return &httpwire.Error{Code: codeTargetUnknown, Message: "nothing is open under this id"}
	case errors.Is(err, keep.ErrNotTheirs):
		return &httpwire.Error{Code: codeOwnAccount, Message: "only accounts of other people can do this"}
	case errors.Is(err, keep.ErrNoActor):
		return &httpwire.Error{Code: codeSiteRefused, Reason: "not_seen", Message: "no connected account sees this now"}
	}
	return err
}

func texts(all Labels) []string {
	out := make([]string, len(all))
	for i, l := range all {
		out[i] = string(l)
	}
	return out
}
