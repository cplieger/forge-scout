// Package view answers what is stored: the lists a person and a program read.
package view

import (
	"cmp"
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
	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/storewire"
	"github.com/cplieger/go/storewire/needsapi"
)

type none = httpwire.None

const (
	adapterName = "view"

	// ListNeeds is the live list of what waits, which is each person's own.
	ListNeeds = "needs"

	fieldCode    = "code"
	fieldLevel   = "level"
	fieldSubject = "subject"
	fieldNew     = "new"

	callNeeds  = "needs.list"
	callStatus = "status.get"
)

// NewNeeds keeps what people mute and see of what waits, in the file of the store that has
// [keep.Parts]. wrong is what is wrong now, with the codes that nobody can tell of, and
// caller the person behind a request and their name.
func NewNeeds(open func() *sqlitestore.Set, wrong func(ctx context.Context) ([]health.Condition, []string, error), caller func(ctx context.Context) (int64, string)) (*needsapi.Needs[NeedCode], error) {
	return needsapi.New[NeedCode](needsapi.Config{
		Open: open, File: keep.File, Conditions: wrong, Entries: keep.Entries, Changes: ListNeeds,
		Caller: func(ctx context.Context) (person, name string) {
			id, name := caller(ctx)
			return keep.PersonOf(id), name
		},
		Read: wire.Right(access.RightView), Mute: wire.Right(accounts.RightTriage), See: wire.Person(access.RightView),
	})
}

// View answers from the store. While that does not open, it has neither Store nor Needs, and
// says what is wrong all the same.
type View struct {
	Store *keep.Store
	// Needs knows what people muted and saw, and since when something is wrong.
	Needs *needsapi.Needs[NeedCode]
	// Wrong is what is wrong now, with the codes that nobody can tell of.
	Wrong func(ctx context.Context) ([]health.Condition, []string, error)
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
	// Version is forge-scout's own.
	Version string
}

// Calls are the calls that read what is stored.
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
	a := &httpwire.Adapter{
		Name: adapterName, Watch: v.watch,
		Specs: map[errcode.Code]httpwire.Spec{
			codeZoneUnknown: {Status: http.StatusBadRequest, Remediation: "Name a zone as Europe/Paris does.", NoEffect: true},
		},
		Owners: []*httpwire.Owner{storewire.Owner()},
		Areas: []httpwire.Area{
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
				Name: callNeeds, Method: http.MethodGet, Path: "/needs", Access: wire.Right(access.RightView), List: true, Personal: true, Adapter: adapterName,
				Query: reflect.TypeFor[NeedQuery](), Response: reflect.TypeFor[Needs](),
				Summary: "List what waits for you", Description: "One row for each reason, so a pull request that fails its checks and waits for your review is there twice: what is broken first, then what somebody has to decide, then what has stood still for long, and in each the oldest first. What is wrong with forge-scout itself is among it, as status.get has it. What waits for an account of somebody else alone is not there." + others, Searches: []string{fieldTitle, fieldRepository},
			},
		}...),
		Bindings: append(calls,
			httpwire.Bind(callNeeds, v.needs),
		),
	}
	for i := range a.Endpoints {
		a.Endpoints[i].Changes = shows[a.Endpoints[i].Name]
	}
	return a
}

// Outage are those of the calls that say what is wrong, for a view without a store.
func (v *View) Outage() *httpwire.Adapter {
	a, says := v.Calls(), []string{callStatus, "status.codes.all", callNeeds}
	a.Endpoints = slices.DeleteFunc(a.Endpoints, func(e httpwire.Endpoint) bool { return !slices.Contains(says, e.Name) }) //nolint:gocritic // the form that slices asks for
	a.Bindings = []httpwire.Binding{httpwire.Bind(callStatus, v.status), httpwire.Bind("status.codes.all", codes), httpwire.Bind(callNeeds, v.needs)}
	a.Areas = []httpwire.Area{{Name: "needs", Description: "What is wrong with forge-scout."}, {Name: "status", Description: "How it stands, in a few numbers."}}
	return a
}

// needsOf are the lists that say what waits.
var needsOf = []string{
	keep.ChangedWaiting, keep.ChangedPulls, keep.ChangedIssues, keep.ChangedRuns, keep.ChangedWorkflows, keep.ChangedFindings, keep.ChangedRepositories, keep.ChangedConnections,
}

// shows are the lists each read depends on.
var shows = map[string][]string{
	callNeeds:            {ListNeeds},
	callStatus:           {ListNeeds},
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
	if v.Store == nil {
		return func() {}
	}
	return v.Store.DB().OnSaved(func(all []sqlitestore.Change) {
		waits := false
		for i := range all {
			moved(all[i].Kind)
			waits = waits || slices.Contains(needsOf, all[i].Kind)
		}
		if waits {
			moved(ListNeeds)
		}
	})
}

func (v *View) needs(ctx context.Context, c httpwire.Call[none, NeedQuery, none, none]) (l Needs, _ error) {
	l.At = time.Now().UTC()
	wrong, err := v.wrong(ctx)
	if err != nil {
		return l, err
	}
	all, err := v.rows(ctx, wrong)
	if err != nil {
		return l, err
	}
	rows, things := []Need{}, map[string]bool{}
	counts := map[string]map[string]int64{fieldCode: {}, fieldLevel: {}, fieldSubject: {}, fieldNew: {}}
	for i := range all {
		n := &all[i].Need
		if c.Query.takes(n, "") {
			rows = append(rows, *n)
			things[all[i].thing] = true
		}
		for filter, value := range map[string]string{fieldCode: string(n.Code), fieldLevel: string(n.Level), fieldSubject: string(n.Subject), fieldNew: strconv.FormatBool(n.New)} {
			if c.Query.Counts && c.Query.takes(n, filter) {
				counts[filter][value]++
			}
		}
	}
	if c.Query.Counts {
		for filter, of := range counts {
			l.Count(filter, of)
		}
	}
	l.Items = Number(len(things))
	l.List, err = wire.Short(&c, rows, func(n *Need) string { return string(n.Code) + " " + string(n.ID) })
	return l, err
}

// wrong is what is wrong now, and since when.
func (v *View) wrong(ctx context.Context) (all []health.Condition, err error) {
	if v.Needs == nil {
		all, _, err = v.Wrong(ctx)
	} else {
		all, _, err = v.Needs.Conditions(ctx)
	}
	return all, err
}

// judged says of what is wrong what person did with it, which is nothing while nobody can tell.
func (v *View) judged(ctx context.Context, person string, wrong []health.Condition) ([]needsapi.Need[NeedCode], error) {
	entries, out := make([]needsapi.Entry, len(wrong)), make([]needsapi.Need[NeedCode], len(wrong))
	for i := range wrong {
		e := needsapi.OfCondition(&wrong[i])
		entries[i] = e
		out[i] = needsapi.Need[NeedCode]{Since: told(e.Since), Code: NeedCode(e.Code), ID: needsapi.ID(e.ID), Mark: needsapi.Mark(e.Mark), Level: e.Level}
	}
	if v.Needs == nil {
		return out, nil
	}
	return v.Needs.Judge(ctx, person, entries)
}

// row is a row of the list and what it is of, which another row can be of too.
type row struct {
	thing string
	Need
}

// rows are all that waits for the person behind ctx, and wrong with it, the most pressing
// first and the oldest before the others.
func (v *View) rows(ctx context.Context, wrong []health.Condition) ([]row, error) {
	id, _ := v.Caller(ctx)
	judged, err := v.judged(ctx, keep.PersonOf(id), wrong)
	if err != nil {
		return nil, err
	}
	all := make([]row, 0, len(wrong))
	for i := range wrong {
		c := &status.Codes[slices.IndexFunc(status.Codes, func(c health.Code) bool { return c.Name == wrong[i].Code })]
		all = append(all, row{c.Name + " " + wrong[i].ID, Need{Need: judged[i], Facts: wrong[i].Facts, Subject: cmp.Or(Subject(c.Subject), subjectApp), Title: Text(c.Meaning)}})
	}
	waits, err := v.waits(ctx, id)
	for i := range waits {
		all = append(all, row{waits[i].Thing(), need(&waits[i])})
	}
	rank := func(n *Need) int { return slices.Index(n.Level.Values(), string(n.Level)) }
	since := func(n *Need) (t time.Time) {
		if n.Since != nil {
			t = *n.Since
		}
		return t
	}
	// What is wrong with forge-scout stands before what is as old, and the store has the others in their order.
	slices.SortStableFunc(all, func(a, b row) int { //nolint:gocritic // the form that slices asks for
		return cmp.Or(cmp.Compare(rank(&a.Need), rank(&b.Need)), since(&a.Need).Compare(since(&b.Need)))
	})
	return all, err
}

// waits is a stored reason, with what people did with it.
type waits struct {
	keep.Need
	judged needsapi.Need[NeedCode]
}

// waits are the stored reasons for a person but those that the settings leave out. One that
// was muted before it moved to everybody, or from there, is so under the name it had then.
func (v *View) waits(ctx context.Context, person int64) ([]waits, error) {
	if v.Store == nil {
		return nil, nil
	}
	all, err := v.Store.Needs(ctx, person)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(n keep.Need) bool { return v.leavesOut(&n) }) //nolint:gocritic // the form that slices asks for
	entries := make([]needsapi.Entry, 0, 2*len(all))
	for i := range all {
		entries = append(entries, all[i].Entry(), all[i].Twin(person))
	}
	judged, err := v.Needs.Judge(ctx, keep.PersonOf(person), entries)
	if err != nil {
		return nil, err
	}
	out := make([]waits, len(all))
	for i := range all {
		own, twin := &judged[2*i], &judged[2*i+1]
		if own.MutedAt == nil && twin.MutedAt != nil {
			own = twin
		}
		own.New = own.New || twin.New // the end of a mute is news under either name
		out[i] = waits{all[i], *own}
	}
	return out, nil
}

// leavesOut reports a reason of what the settings leave out. It is stored all the
// same, with its mute, for the day the rule goes.
func (v *View) leavesOut(n *keep.Need) bool {
	if n.Item.Number == 0 {
		return v.Unread(n.Web, &forge.Repo{Path: n.Repo})
	}
	return v.LeavesOut(n.Web, &forge.Item{Kind: n.Item.Kind, Repo: n.Repo, Author: n.Author, Robot: n.Robot, Labels: n.Labels, Title: n.Title, Draft: n.Draft}) != 0
}

func need(n *waits) Need {
	r := Need{
		Need: n.judged, UpdatedAt: told(n.Updated), Subject: Subject(n.Kind), Site: Text(n.Web), Repository: Text(n.Repo), Title: Cut(n.Title), URL: Cut(n.URL),
		Author: Text(n.Author), Branch: Cut(n.Branch), Place: Cut(n.Place), Severity: Severity(n.Severity), Number: Number(n.Item.Number), Draft: n.Draft, Mine: n.Person != 0,
	}
	if n.Item.Number != 0 {
		_, id, _ := strings.Cut(n.Thing(), "/")
		r.ItemID = ID(id)
	}
	return r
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

// takes reports whether q chooses n, by all its filters but the one named.
func (q *NeedQuery) takes(n *Need, but string) bool {
	return (n.MutedAt != nil) == q.Muted && (but == fieldNew || n.New || !q.New) && (n.Mine || !q.Mine) &&
		(but == fieldCode || among(q.Code, n.Code)) && (but == fieldLevel || among(q.Level, n.Level)) && (but == fieldSubject || among(q.Subject, n.Subject)) &&
		q.covers(n.Repository, n.Title)
}

// among reports v among all, or no wish at all.
func among[T comparable](all []T, v T) bool { return len(all) == 0 || slices.Contains(all, v) }

// below reports a repository of owner's, or of a group below it.
func below(repository, owner Text) bool {
	return owner == "" || strings.HasPrefix(strings.ToLower(string(repository)), strings.ToLower(string(owner))+"/")
}
