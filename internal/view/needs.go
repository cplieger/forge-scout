// Package view answers what is stored: the lists a person and a program read.
package view

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire"
)

type none = httpwire.None

const (
	adapterName = "view"

	codeNeedUnknown errcode.Code = "need_unknown"
)

// View answers from the store.
type View struct {
	Store *keep.Store
	// Caller is the person behind a request, or whose key it carries, and
	// their name.
	Caller func(ctx context.Context) (id int64, name string)
	// LeavesOut is the number of the first rule of the settings that leaves out an item at
	// the site with this web address, counted from 1, and 0 where none does.
	LeavesOut func(site string, it *forge.Item) int
	// Unread reports a repository there that a person does not want to read.
	Unread func(site string, r *forge.Repo) bool
	// Offers are what the site of a connection has, and false until it has said so.
	Offers func(connection int64) (map[forge.Feature]forge.Offer, bool)
	// Acts is how it stands with what the caller wants to do with a thing.
	Acts Acts
	// Zone is where a day begins at midnight, unless a call names another place.
	Zone func() *time.Location
	// Trouble is why the last round of a connection read nothing, or empty.
	Trouble func(connection int64) string
	// Wrong is what is wrong with forge-scout or a site now.
	Wrong func(ctx context.Context) ([]health.Condition, error)
	// OnWrong calls changed whenever something begins or ends to be wrong, until stop.
	OnWrong func(changed func()) (stop func())
	// Version is forge-scout's own.
	Version string
}

// Calls are the calls that read what is stored, and those by which a person says
// what they saw and what they do not want to see.
func (v *View) Calls() *httpwire.Adapter {
	rows, calls := v.lists()
	row, call := v.capabilities()
	rows, calls = append(rows, row), append(calls, call)
	counting, counts := v.overview()
	rows, calls = append(rows, counting...), append(calls, counts...)
	lines, stand := v.queueing()
	rows, calls = append(rows, lines...), append(calls, stand...)
	charts, drawn := v.stats()
	rows, calls = append(rows, charts...), append(calls, drawn...)
	seen := wire.Right(access.RightView)
	seen.Class, seen.Schemes = httpwire.Session, seen.Schemes[:1]
	a := &httpwire.Adapter{
		Name: adapterName, Watch: v.watch,
		Specs: map[errcode.Code]httpwire.Spec{
			codeNeedUnknown: {Status: http.StatusNotFound, Remediation: "Read needs.list again: this reason is gone, or holds for something newer.", NoEffect: true},
			codeZoneUnknown: {Status: http.StatusBadRequest, Remediation: "Name a zone as Europe/Paris does.", NoEffect: true},
		},
		Owners: []*httpwire.Owner{storewire.Owner()},
		Areas: []httpwire.Area{
			{Name: "needs", Description: "What waits for a person, and why."},
			{Name: "pulls", Description: "The open pull requests."},
			{Name: "issues", Description: "The open issues."},
			{Name: "runs", Description: "What ran lately."},
			{Name: "workflows", Description: "The workflows, and whether they run and pass."},
			{Name: "findings", Description: "The open security findings."},
			{Name: "repositories", Description: "The repositories that are read."},
			{Name: "owners", Description: "Whose repositories are read."},
			{Name: "status", Description: "How it stands, in a few numbers."},
			{Name: "queues", Description: "The merge queues, and how full they are."},
			{Name: "stats", Description: "The runs and what is open, day by day, as charts take them."},
			{Name: "capabilities", Description: "What each connected site offers, and why something is missing."},
		},
		Endpoints: append(rows, []httpwire.Endpoint{
			{
				Name: "needs.list", Method: http.MethodGet, Path: "/needs", Access: wire.Right(access.RightView), List: true, Adapter: adapterName,
				Query: reflect.TypeFor[NeedQuery](), Response: reflect.TypeFor[Needs](),
				Summary: "List what waits for you", Description: "One row for each reason, so a pull request that fails its checks and waits for your review is there twice: what is broken first, then what somebody has to decide, then what has stood still for long, and in each the oldest first. What waits for an account of somebody else alone is not there." + others, Searches: []string{fieldTitle, fieldRepository},
			},
			{
				Name: "needs.mute", Method: http.MethodPost, Path: "/needs/mute", Access: wire.Right(accounts.RightTriage), Adapter: adapterName,
				Request: reflect.TypeFor[MuteRequest](), Codes: []errcode.Code{codeNeedUnknown},
				Summary: "Mute a reason", Description: "Takes one reason out of the list for as long as it is the same: a new commit, a new failure or a new word brings it back. What waits for you alone (mine) is muted for you alone, everything else for everybody. Send mark as the row had it: where the reason holds for something newer by now, nothing is muted.",
			},
			{
				Name: "needs.unmute", Method: http.MethodPost, Path: "/needs/unmute", Access: wire.Right(accounts.RightTriage), Adapter: adapterName,
				Request: reflect.TypeFor[UnmuteRequest](), Codes: []errcode.Code{codeNeedUnknown},
				Summary: "Show a muted reason again", Description: "Ends the mute of a reason. needs.list with muted=true has them.",
			},
			{
				Name: "needs.seen", Method: http.MethodPost, Path: "/needs/seen", Access: seen, Adapter: adapterName,
				Request: reflect.TypeFor[SeenRequest](),
				Summary: "Say that you saw the list", Description: "Keeps that you have seen what waited at that time: only what comes up later is new for you then. The time never goes back, and one that has not come yet counts as now.",
			},
		}...),
		Bindings: append(calls,
			httpwire.Bind("needs.list", v.needs), httpwire.Bind("needs.mute", v.mute), httpwire.Bind("needs.unmute", v.unmute), httpwire.Bind("needs.seen", v.seen),
		),
	}
	for i := range a.Endpoints {
		a.Endpoints[i].Changes = shows[a.Endpoints[i].Name]
	}
	return a
}

// listWrong is the live list of what is wrong.
const listWrong = "conditions"

// shows are the lists each read depends on.
var shows = map[string][]string{
	"needs.list": {
		keep.ChangedWaiting, keep.ChangedMutes, keep.ChangedPulls, keep.ChangedIssues, keep.ChangedRuns,
		keep.ChangedWorkflows, keep.ChangedFindings, keep.ChangedRepositories, wire.ListSettings,
	},
	"status.get": {
		keep.ChangedWaiting, keep.ChangedMutes, keep.ChangedPulls, keep.ChangedIssues, keep.ChangedRepositories, keep.ChangedConnections, wire.ListSettings, listWrong,
	},
	"queues.list":        {keep.ChangedQueues, keep.ChangedRepositories, keep.ChangedConnections, wire.ListSettings},
	"stats.queues":       {keep.ChangedQueues, keep.ChangedHistory, keep.ChangedRepositories, keep.ChangedConnections, wire.ListSettings},
	"pulls.list":         {keep.ChangedPulls, keep.ChangedRuns, keep.ChangedWaiting, keep.ChangedRepositories, keep.ChangedConnections, wire.ListSettings, keep.ChangedActions},
	"issues.list":        {keep.ChangedIssues, keep.ChangedWaiting, keep.ChangedRepositories, keep.ChangedConnections, wire.ListSettings, keep.ChangedActions},
	"runs.list":          {keep.ChangedRuns, keep.ChangedRepositories, keep.ChangedConnections, keep.ChangedActions},
	"workflows.list":     {keep.ChangedWorkflows, keep.ChangedRuns, keep.ChangedWaiting, keep.ChangedRepositories, keep.ChangedConnections, keep.ChangedActions},
	"findings.list":      {keep.ChangedFindings, keep.ChangedRepositories},
	"repositories.list":  {keep.ChangedRepositories, keep.ChangedPulls, keep.ChangedIssues, keep.ChangedFindings},
	"owners.list":        {keep.ChangedRepositories, keep.ChangedPulls, keep.ChangedIssues, keep.ChangedFindings},
	"capabilities.list":  {keep.ChangedConnections, keep.ChangedRepositories},
	"stats.runs":         {keep.ChangedRuns, keep.ChangedHistory, keep.ChangedRepositories, keep.ChangedConnections},
	"stats.repositories": {keep.ChangedRuns, keep.ChangedHistory, keep.ChangedRepositories},
	"stats.workflows":    {keep.ChangedRuns, keep.ChangedHistory, keep.ChangedRepositories},
	"stats.times":        {keep.ChangedRuns, keep.ChangedHistory, keep.ChangedRepositories, keep.ChangedConnections},
	"stats.open":         {keep.ChangedHistory, keep.ChangedConnections},
}

// watch has moved called for each list that a save changed, until stop. A setting
// holds a moment after its save, so its own list is told of by the settings.
func (v *View) watch(moved func(list string, persons ...string)) (stop func()) {
	saved, wrong := v.Store.DB().OnSaved(func(all []sqlitestore.Change) {
		for i := range all {
			moved(all[i].Kind)
		}
	}), v.OnWrong(func() { moved(listWrong) })
	return func() { saved(); wrong() }
}

func (v *View) needs(ctx context.Context, c httpwire.Call[none, NeedQuery, none, none]) (l Needs, _ error) {
	rows, items, err := v.rows(ctx, &c.Query)
	if err != nil {
		return l, err
	}
	l.Items = Number(items)
	l.List, err = wire.Short(&c, rows, func(n *Need) string { return string(n.ID) })
	return l, err
}

// rows are the reasons that q asks for, for the person behind ctx, and of how many
// things they are.
func (v *View) rows(ctx context.Context, q *NeedQuery) (rows []Need, things int, _ error) {
	id, _ := v.Caller(ctx)
	all, err := v.Store.Needs(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	seen, err := v.Store.Seen(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	rows, items := []Need{}, map[string]bool{}
	for i := range all {
		n := need(&all[i], seen)
		if q.takes(&n) && !v.leavesOut(&all[i]) {
			rows = append(rows, n)
			items[thing(&all[i])] = true
		}
	}
	return rows, len(items), nil
}

// leavesOut reports a reason of what the settings leave out. It is stored all the
// same, with its mute, for the day the rule goes.
func (v *View) leavesOut(n *keep.Need) bool {
	if n.Item.Number == 0 {
		return v.Unread(n.Web, &forge.Repo{Path: n.Repo})
	}
	return v.LeavesOut(n.Web, &forge.Item{Kind: n.Item.Kind, Repo: n.Repo, Author: n.Author, Robot: n.Robot, Labels: n.Labels, Title: n.Title, Draft: n.Draft}) != 0
}

// thing names what a reason is of.
func thing(n *keep.Need) string {
	return strings.Join([]string{number(n.Site), number(n.RepoID), n.Item.Repo, n.Kind, number(int64(n.Item.Number)), n.Finding, n.Workflow, n.Branch}, "\x1f")
}

func need(n *keep.Need, seen time.Time) Need {
	return Need{
		Since: told(n.Since), UpdatedAt: told(n.Updated), MutedAt: told(n.MutedAt), MutedBy: Text(n.MutedBy), ID: NeedID(strconv.FormatInt(n.ID, 10)), Mark: Text(n.Mark),
		Reason: Reason(n.Reason), Band: bands[n.Reason.Band()], Kind: Kind(n.Kind), Site: Text(n.Web), Repository: Text(n.Repo), Title: Cut(n.Title), URL: Cut(n.URL),
		Author: Text(n.Author), Branch: Cut(n.Branch), Place: Cut(n.Place), Severity: Severity(n.Severity), Number: Number(n.Item.Number), Draft: n.Draft,
		New: n.Up.After(seen), Mine: n.Person != 0,
	}
}

func told(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return new(t.UTC())
}

// Cut takes the end off what a stranger wrote longer than any site shows.
func Cut(s string) Text {
	_, most := Text("").Bytes()
	if len(s) > most {
		s = strings.ToValidUTF8(s[:most], "")
	}
	return Text(s)
}

func (q *NeedQuery) takes(n *Need) bool {
	return (n.MutedAt != nil) == q.Muted && (n.New || !q.New) && (n.Mine || !q.Mine) &&
		among(q.Reason, n.Reason) && among(q.Band, n.Band) && among(q.Kind, n.Kind) &&
		q.covers(n.Repository, n.Title)
}

// among reports v among all, or no wish at all.
func among[T comparable](all []T, v T) bool { return len(all) == 0 || slices.Contains(all, v) }

// below reports a repository of owner's, or of a group below it.
func below(repository, owner Text) bool {
	return owner == "" || strings.HasPrefix(strings.ToLower(string(repository)), strings.ToLower(string(owner))+"/")
}

func (v *View) mute(ctx context.Context, c httpwire.Call[none, none, MuteRequest, none]) (none, error) {
	id, name := v.Caller(ctx)
	return known(v.Store.Mute(ctx, id, c.Body.ID.number(), string(c.Body.Mark), name, time.Now()))
}

func (v *View) unmute(ctx context.Context, c httpwire.Call[none, none, UnmuteRequest, none]) (none, error) {
	id, _ := v.Caller(ctx)
	return known(v.Store.Unmute(ctx, id, c.Body.ID.number()))
}

func known(did bool, err error) (none, error) {
	if err == nil && !did {
		err = &httpwire.Error{Code: codeNeedUnknown, Message: "no such reason waits"}
	}
	return none{}, err
}

func (v *View) seen(ctx context.Context, c httpwire.Call[none, none, SeenRequest, none]) (none, error) {
	id, _ := v.Caller(ctx)
	at := c.Body.At
	if now := time.Now(); at.After(now) {
		at = now
	}
	return none{}, v.Store.See(ctx, id, at)
}
