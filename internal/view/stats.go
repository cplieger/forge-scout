package view

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the image has no zones of its own

	"github.com/cplieger/access"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/measure/v3"
)

// codeZoneUnknown refuses the name of a time zone there is not.
const codeZoneUnknown errcode.Code = "zone_unknown"

// The numbers of the charts. Only charts have them, and /metrics serves none.
var (
	runsEnded = measure.NewGaugeDesc("runs_ended", "Runs that ended, by the day they began.", measure.UnitCount, nil, measure.WithExport(measure.ExportChartdata))
	runTime   = measure.NewGaugeDesc("run_time", "How long a run on the default branch or for a version took, by the day it began.", measure.UnitSeconds, nil, measure.WithExport(measure.ExportChartdata))
	openNow   = measure.NewGaugeDesc("open", "What was open at the end of a day.", measure.UnitCount, nil, measure.WithExport(measure.ExportChartdata))
)

const (
	// mostSeries is how many values the runs of a day are told apart by; the rest is
	// others.
	mostSeries = 5
	// othersKey is no repository's name and no result.
	othersKey = "(others)"
	usualDays = 30
	// mostDays is as long as the settings let the history be.
	mostDays = 1096
	// fewestTimed is how many timed runs a workflow needs for its times to say
	// something.
	fewestTimed = 3
)

// StatDays is how many days are counted.
type StatDays int32

// Range is up to as long as what is counted can be kept.
func (StatDays) Range() (lo, hi int64) { return 1, mostDays }

// Counted says which days, and whose.
type Counted struct {
	// Days are the last ones, today among them, 30 where it is left out.
	Days StatDays `json:"days,omitempty"`
	// Zone is whose midnight a day begins at, by its IANA name such as Europe/Paris, and
	// the one of the settings where it is left out.
	Zone Text `json:"zone,omitempty"`
	Site Text `json:"site,omitempty"`
}

// bounds are the first moments of the days that c asks for, and of tomorrow.
func (v *View) bounds(c *Counted) ([]time.Time, error) {
	zone, err := v.Zone(), error(nil)
	if c.Zone != "" {
		zone, err = time.LoadLocation(string(c.Zone))
	}
	if err != nil || c.Zone == "Local" {
		return nil, &httpwire.Error{Code: codeZoneUnknown, Message: "there is no time zone of this name"}
	}
	return chartdata.LastDays(time.Now(), zone, int(cmp.Or(c.Days, usualDays))), nil
}

// SplitBy is what the runs of a day are told apart by.
type SplitBy string

// The ways.
const (
	byResult     SplitBy = "result"
	byOwner      SplitBy = "owner"
	byRepository SplitBy = fieldRepository
)

// Values lists the ways.
func (SplitBy) Values() []string {
	return []string{string(byResult), string(byOwner), string(byRepository)}
}

// Bytes bounds a SplitBy.
func (SplitBy) Bytes() (lo, hi int) { return 1, 40 }

// of is what s says of a tally.
func (s SplitBy) of(t *keep.Tally) string {
	switch s {
	case byOwner:
		return at(t) + t.Repo[:max(0, strings.LastIndexByte(t.Repo, '/'))]
	case byRepository:
		return at(t) + t.Repo
	}
	return string(ResultOf(t.Verdict))
}

// at is where t's repository is: two sites can have one of the same name.
func at(t *keep.Tally) string {
	return strings.TrimPrefix(strings.TrimPrefix(t.Web, "https://"), "http://") + "/"
}

// RunStatsQuery is which runs to count.
type RunStatsQuery struct {
	// By is result where it is left out.
	By SplitBy `json:"by,omitempty"`
	// Result counts the runs that ended like this alone.
	Result Results `json:"result,omitempty"`
	Counted
	Owner      Text `json:"owner,omitempty"`
	Repository Text `json:"repository,omitempty"`
}

func (q *RunStatsQuery) takes(t *keep.Tally) bool {
	of := Of{Owner: q.Owner, Repository: q.Repository}
	return (q.Site == "" || same(q.Site, Text(t.Web))) && of.covers(Text(t.Repo)) && among(q.Result, ResultOf(t.Verdict))
}

// OpenStatsQuery is which counts to answer.
type OpenStatsQuery struct {
	Counted
	// Of tells one kind apart, in place of all of them beside each other.
	Of OpenOf `json:"of,omitempty"`
}

// OpenOf is what is told apart: pull requests and issues by their age, and findings by how
// bad they are.
type OpenOf string

// The kinds.
const (
	ofPulls    OpenOf = "pulls"
	ofIssues   OpenOf = "issues"
	ofFindings OpenOf = "findings"
)

// Values lists the kinds.
func (OpenOf) Values() []string {
	return []string{string(ofPulls), string(ofIssues), string(ofFindings)}
}

// Bytes bounds an OpenOf.
func (OpenOf) Bytes() (lo, hi int) { return 1, 40 }

// openLine is one line of the chart: its key and its number in a count.
type openLine struct {
	of  func(*keep.OpenCount) int
	key string
}

// lines are those of the chart.
func (o OpenOf) lines() (all []openLine) {
	switch o {
	case ofPulls:
		return byAge(func(c *keep.OpenCount) (int, *[3]int) { return c.Pulls, &c.PullAges })
	case ofIssues:
		return byAge(func(c *keep.OpenCount) (int, *[3]int) { return c.Issues, &c.IssueAges })
	case ofFindings:
		for i, s := range keep.Severities {
			all = append(all, openLine{key: string(s), of: func(c *keep.OpenCount) int { return c.Findings[i] }})
		}
		return all
	}
	return []openLine{
		{key: "pulls", of: func(c *keep.OpenCount) int { return c.Pulls }},
		{key: "issues", of: func(c *keep.OpenCount) int { return c.Issues }},
		{key: "waiting", of: func(c *keep.OpenCount) int { return c.Waiting }},
	}
}

// ages are the days under which an item belongs to each of a count's ages.
var ages = [3]int{7, 30, 90}

func byAge(of func(*keep.OpenCount) (all int, young *[3]int)) (lines []openLine) {
	for i, days := range ages {
		lines = append(lines, openLine{key: fmt.Sprintf("under_%d_days", days), of: func(c *keep.OpenCount) int { _, young := of(c); return young[i] }})
	}
	return append(lines, openLine{key: "older", of: func(c *keep.OpenCount) int { all, young := of(c); return all - young[0] - young[1] - young[2] }})
}

// RepositoryStatsQuery is a page of the repositories.
type RepositoryStatsQuery struct {
	Counted
	Owner Text `json:"owner,omitempty"`
	httpwire.Page
}

// RepositoryStats is how the runs of a repository went.
type RepositoryStats struct {
	// CountedFrom is since when its runs are counted, where that is later than the first
	// of the days.
	CountedFrom *time.Time `json:"counted_from,omitempty"`
	Site        Text       `json:"site"`
	Repository  Text       `json:"repository"`
	Runs        Number     `json:"runs"`
	Failed      Number     `json:"failed"`
	// FailedOnDefault are those of them on the default branch or for a version.
	FailedOnDefault Number `json:"failed_on_default"`
}

// dayBins are the days between bounds as a chart has them.
func dayBins(bounds []time.Time) []chartdata.Bin {
	bins := make([]chartdata.Bin, len(bounds)-1)
	for i := range bins {
		bins[i] = chartdata.Bin{From: float64(bounds[i].UnixMilli()), To: float64(bounds[i+1].UnixMilli())}
	}
	return bins
}

// series adds up what each key has on each of n days, the largest first, the rest
// together.
func series(of map[string][]float64, n int) []chartdata.Series {
	total := map[string]float64{}
	for k, days := range of {
		for _, v := range days {
			total[k] += v
		}
	}
	keys := slices.SortedFunc(maps.Keys(of), func(a, b string) int { return cmp.Or(cmp.Compare(total[b], total[a]), cmp.Compare(a, b)) })
	out := make([]chartdata.Series, 0, mostSeries)
	for i, k := range keys {
		if i < mostSeries-1 || len(keys) == mostSeries {
			out = append(out, chartdata.Series{Key: k, Values: of[k]})
			continue
		}
		if i == mostSeries-1 {
			out = append(out, chartdata.Series{Key: othersKey, Values: make([]float64, n)})
		}
		for day, v := range of[k] {
			out[mostSeries-1].Values[day] += v
		}
	}
	return out
}

// Why what is counted lacks something: a connection was made later than the first of
// the days, or what is older was dropped since.
const (
	notCountedYet = "connected_later"
	notKept       = "not_kept"
)

// runsRead is whether the runs since first were read whole at every connection to site,
// or at every one at all.
func (v *View) runsRead(ctx context.Context, site Text, first time.Time) (measure.Read, error) {
	all, err := v.Store.Connections(ctx)
	if err != nil {
		return measure.Read{}, err
	}
	all = slices.DeleteFunc(all, func(c keep.Connection) bool { return site != "" && !same(site, Text(c.Web)) })
	for i := range all {
		var reads map[string]keep.Read
		if reads, err = v.Store.Reads(ctx, all[i].ID); err != nil {
			return measure.Read{}, err
		}
		if reads[keep.DaysOfRuns].FirstWhole.IsZero() {
			return measure.Read{State: measure.ReadPartial, Reason: string(notReadYet)}, nil
		}
	}
	if slices.ContainsFunc(all, func(c keep.Connection) bool { return keep.RunsFrom(c.Created).After(first) }) {
		return measure.Read{State: measure.ReadPartial, Reason: notCountedYet}, nil
	}
	from, err := v.Store.CountedFrom(ctx)
	if err != nil {
		return measure.Read{}, err
	}
	if slices.ContainsFunc(all, func(c keep.Connection) bool { return from[c.Web].After(first) }) {
		return measure.Read{State: measure.ReadPartial, Reason: notKept}, nil
	}
	return measure.Read{State: measure.ReadComplete}, nil
}

// notReadable is why a chart of findings lacks some: a site does not show them to the
// account of a connection.
const notReadable = "not_readable"

// findingsRead is whether the findings were ever read at every one of conns to site, but
// for repositories that have none and those that a person leaves out.
func (v *View) findingsRead(ctx context.Context, conns []keep.Connection, site Text) (measure.Read, error) {
	for i := range conns {
		if site != "" && !same(site, Text(conns[i].Web)) {
			continue
		}
		reads, err := v.Store.Reads(ctx, conns[i].ID)
		if err != nil {
			return measure.Read{}, err
		}
		for name, r := range reads {
			switch {
			case !strings.HasPrefix(name, "findings ") || !r.FirstWhole.IsZero() || r.Cut == keep.LeftOut || r.Cut == forgeapi.CodeFeatureOff || r.Cut == forgeapi.CodeTierRequired:
			case r.Cut == "":
				return measure.Read{State: measure.ReadPartial, Reason: string(notReadYet)}, nil
			default:
				return measure.Read{State: measure.ReadPartial, Reason: notReadable}, nil
			}
		}
	}
	return measure.Read{State: measure.ReadComplete}, nil
}

func (v *View) runStats(ctx context.Context, c httpwire.Call[none, RunStatsQuery, none, none]) (f chartdata.BinsFrame, _ error) {
	bounds, err := v.bounds(&c.Query.Counted)
	if err != nil {
		return f, err
	}
	all, err := v.Store.Tallies(ctx, bounds)
	if err != nil {
		return f, err
	}
	from, err := v.Store.CountedFrom(ctx)
	if err != nil {
		return f, err
	}
	maps.DeleteFunc(from, func(web string, _ time.Time) bool { return c.Query.Site != "" && !same(c.Query.Site, Text(web)) })
	read, err := v.runsRead(ctx, c.Query.Site, bounds[0])
	if err != nil {
		return f, err
	}
	n, of := len(bounds)-1, map[string][]float64{}
	for i := range all {
		if t := &all[i]; c.Query.takes(t) {
			k := c.Query.By.of(t)
			if of[k] == nil {
				of[k] = make([]float64, n)
			}
			of[k][t.Stretch] += float64(t.Runs)
		}
	}
	lines := series(of, n)
	uncounted(lines, bounds, from)
	return chartdata.NewBinsFrame(runsEnded, chartdata.AxisTime, dayBins(bounds), lines, chartdata.WithOpen(true), chartdata.WithRead(read))
}

// uncounted makes each day a gap that began before the first of from: a part of a day looks
// like a quiet one.
func uncounted(lines []chartdata.Series, bounds []time.Time, from map[string]time.Time) {
	for day := range len(bounds) - 1 {
		for _, t := range from {
			if !t.After(bounds[day]) {
				return
			}
		}
		for i := range lines {
			lines[i].Values[day] = math.NaN()
		}
	}
}

func (v *View) repositoryStats(ctx context.Context, c httpwire.Call[none, RepositoryStatsQuery, none, none]) (l httpwire.List[RepositoryStats], _ error) {
	bounds, err := v.bounds(&c.Query.Counted)
	if err != nil {
		return l, err
	}
	all, err := v.Store.Tallies(ctx, bounds)
	if err != nil {
		return l, err
	}
	from, err := v.Store.CountedFrom(ctx)
	if err != nil {
		return l, err
	}
	q := RunStatsQuery{Counted: c.Query.Counted, Owner: c.Query.Owner}
	rows := repositoryRows(all, q.takes)
	late(rows, from, bounds[0])
	return wire.Short(&c, rows, func(r *RepositoryStats) string { return string(r.Site) + " " + string(r.Repository) })
}

// late says of each row since when it is counted, where that is after first.
func late(rows []RepositoryStats, from map[string]time.Time, first time.Time) {
	for i := range rows {
		if t := from[string(rows[i].Site)]; t.After(first) {
			rows[i].CountedFrom = &t
		}
	}
}

// repositoryRows adds up each repository, those with the most failures on their
// default branch first.
func repositoryRows(all []keep.Tally, takes func(*keep.Tally) bool) []RepositoryStats {
	at := map[[2]string]*RepositoryStats{}
	for i := range all {
		t := &all[i]
		if !takes(t) {
			continue
		}
		k := [2]string{t.Web, t.Repo}
		if at[k] == nil {
			at[k] = &RepositoryStats{Site: Text(t.Web), Repository: Text(t.Repo)}
		}
		at[k].Runs += Number(t.Runs)
		if t.Verdict == forge.VerdictFailing {
			at[k].Failed += Number(t.Runs)
			if t.Judges {
				at[k].FailedOnDefault += Number(t.Runs)
			}
		}
	}
	rows := make([]RepositoryStats, 0, len(at))
	for _, r := range at {
		rows = append(rows, *r)
	}
	slices.SortFunc(rows, func(a, b RepositoryStats) int {
		return cmp.Or(cmp.Compare(b.FailedOnDefault, a.FailedOnDefault), cmp.Compare(b.Failed, a.Failed), alphabetic(a.Repository, b.Repository), alphabetic(a.Site, b.Site))
	})
	return rows
}

// WorkflowTimes is how long the runs of a workflow took on the default branch and for
// versions.
type WorkflowTimes struct {
	Site       Text `json:"site"`
	Repository Text `json:"repository"`
	// Workflow is its file, or its name where the site tells no file.
	Workflow Text `json:"workflow"`
	Name     Text `json:"name"`
	// Runs is how many are timed. Half of them took no longer than MedianMS, and 95 of
	// 100 no longer than P95MS.
	Runs     Number `json:"runs"`
	MedianMS Number `json:"median_ms"`
	P95MS    Number `json:"p95_ms"`
	// Repaired is how many failed first and passed once they were started again.
	Repaired Number `json:"repaired"`
}

// WorkflowStatsQuery is a page of the workflows.
type WorkflowStatsQuery struct {
	Counted
	Owner      Text `json:"owner,omitempty"`
	Repository Text `json:"repository,omitempty"`
	httpwire.Page
}

// TimeStatsQuery is whose runs to time.
type TimeStatsQuery struct {
	Counted
	Owner      Text `json:"owner,omitempty"`
	Repository Text `json:"repository,omitempty"`
	Workflow   Text `json:"workflow,omitempty"`
}

// quantile is the smallest of times, in order, that q of 100 do not exceed.
func quantile(times []int64, q int) int64 { return times[(len(times)*q+99)/100-1] }

// times are the workflows of site and what of covers, with the times of the runs that
// began between the first and the last of bounds.
func (v *View) times(ctx context.Context, bounds []time.Time, site Text, of Of) ([]keep.Times, error) {
	all, err := v.Store.RunTimes(ctx, bounds[0], bounds[len(bounds)-1])
	return slices.DeleteFunc(all, func(t keep.Times) bool { return site != "" && !same(site, Text(t.Web)) || !of.covers(Text(t.Repo)) }), err
}

func (v *View) workflowStats(ctx context.Context, c httpwire.Call[none, WorkflowStatsQuery, none, none]) (l httpwire.List[WorkflowTimes], _ error) {
	bounds, err := v.bounds(&c.Query.Counted)
	if err != nil {
		return l, err
	}
	all, err := v.times(ctx, bounds, c.Query.Site, Of{Owner: c.Query.Owner, Repository: c.Query.Repository})
	if err != nil {
		return l, err
	}
	return wire.Short(&c, workflowRows(all), func(r *WorkflowTimes) string {
		return string(r.Site) + " " + string(r.Repository) + " " + string(r.Workflow)
	})
}

// workflowRows are the workflows with enough timed runs, the slowest first.
func workflowRows(all []keep.Times) []WorkflowTimes {
	rows := []WorkflowTimes{}
	for i := range all {
		t := &all[i]
		if len(t.Runs) < fewestTimed {
			continue
		}
		took := make([]int64, len(t.Runs))
		for j := range took {
			took[j] = t.Runs[j].Took
		}
		slices.Sort(took)
		rows = append(rows, WorkflowTimes{
			Site: Text(t.Web), Repository: Text(t.Repo), Workflow: Text(t.Path), Name: Cut(t.Name), Runs: Number(len(took)), Repaired: Number(t.Repaired),
			MedianMS: Number(quantile(took, 50)), P95MS: Number(quantile(took, 95)),
		})
	}
	slices.SortFunc(rows, func(a, b WorkflowTimes) int {
		return cmp.Or(cmp.Compare(b.P95MS, a.P95MS), cmp.Compare(b.MedianMS, a.MedianMS), alphabetic(a.Repository, b.Repository), alphabetic(a.Workflow, b.Workflow), alphabetic(a.Site, b.Site))
	})
	return rows
}

func (v *View) timeStats(ctx context.Context, c httpwire.Call[none, TimeStatsQuery, none, none]) (f chartdata.SeriesFrame, _ error) {
	bounds, err := v.bounds(&c.Query.Counted)
	if err != nil {
		return f, err
	}
	all, err := v.times(ctx, bounds, c.Query.Site, Of{Owner: c.Query.Owner, Repository: c.Query.Repository})
	if err != nil {
		return f, err
	}
	read, err := v.runsRead(ctx, c.Query.Site, bounds[0])
	if err != nil {
		return f, err
	}
	if w := c.Query.Workflow; w != "" {
		all = slices.DeleteFunc(all, func(t keep.Times) bool { return Text(t.Path) != w })
	}
	return chartdata.NewSeriesFrame(runTime, starts(bounds), timeLines(all, bounds), chartdata.WithOpen(true), chartdata.WithRead(read))
}

// starts are where the days between bounds begin, as a chart has them.
func starts(bounds []time.Time) []float64 {
	x := make([]float64, len(bounds)-1)
	for i := range x {
		x[i] = float64(bounds[i].UnixMilli())
	}
	return x
}

// timeLines are the times of each day over all runs. A day without a run is a gap.
func timeLines(all []keep.Times, bounds []time.Time) []chartdata.Series {
	days := make([][]int64, len(bounds)-1)
	for i := range all {
		for _, r := range all[i].Runs {
			day, _ := slices.BinarySearchFunc(bounds, time.UnixMilli(r.At+1), time.Time.Compare)
			day--
			if day >= 0 && day < len(days) {
				days[day] = append(days[day], r.Took)
			}
		}
	}
	lines := []chartdata.Series{{Key: "median", Values: make([]float64, len(days))}, {Key: "p95", Values: make([]float64, len(days))}}
	for day, took := range days {
		slices.Sort(took)
		for i, q := range []int{50, 95} {
			lines[i].Values[day] = math.NaN()
			if len(took) > 0 {
				lines[i].Values[day] = float64(quantile(took, q)) / 1000
			}
		}
	}
	return lines
}

func (v *View) openStats(ctx context.Context, c httpwire.Call[none, OpenStatsQuery, none, none]) (f chartdata.SeriesFrame, _ error) {
	bounds, err := v.bounds(&c.Query.Counted)
	if err != nil {
		return f, err
	}
	person, _ := v.Caller(ctx)
	all, err := v.Store.OpenCounts(ctx, person, bounds[0])
	if err != nil {
		return f, err
	}
	if c.Query.Site != "" {
		all = slices.DeleteFunc(all, func(o keep.OpenCount) bool { return !same(c.Query.Site, Text(o.Web)) })
	}
	conns, err := v.Store.Connections(ctx)
	if err != nil {
		return f, err
	}
	still := map[int64]bool{}
	for i := range conns {
		still[conns[i].Site] = true
	}
	read := measure.Read{State: measure.ReadComplete}
	if c.Query.Of == ofFindings {
		if read, err = v.findingsRead(ctx, conns, c.Query.Site); err != nil {
			return f, err
		}
	}
	return chartdata.NewSeriesFrame(openNow, starts(bounds), openLines(all, bounds, still, c.Query.Of.lines()), chartdata.WithOpen(true), chartdata.WithRead(read))
}

// openLines are what was open at the end of each day, added over the sites: the last
// count of each until then. One whose site is no longer in still ends with its last
// count, and a day on which nothing was counted anywhere is a gap.
func openLines(all []keep.OpenCount, bounds []time.Time, still map[int64]bool, wanted []openLine) []chartdata.Series {
	n := len(bounds) - 1
	lines := make([]chartdata.Series, len(wanted))
	for i := range lines {
		lines[i] = chartdata.Series{Key: wanted[i].key, Values: slices.Repeat([]float64{math.NaN()}, n)}
	}
	type of struct{ site, person int64 }
	last, ends := map[of]*keep.OpenCount{}, map[int64]time.Time{}
	for i := range all {
		ends[all[i].Site] = all[i].At
	}
	for day := range n {
		var newest time.Time
		for ; len(all) > 0 && all[0].At.Before(bounds[day+1]); all = all[1:] {
			last[of{all[0].Site, all[0].Person}], newest = &all[0], all[0].At
		}
		if newest.Before(bounds[day]) {
			continue
		}
		maps.DeleteFunc(last, func(k of, _ *keep.OpenCount) bool { return !still[k.site] && ends[k.site].Before(bounds[day]) })
		for i := range wanted {
			lines[i].Values[day] = 0
			for _, o := range last {
				lines[i].Values[day] += float64(wanted[i].of(o))
			}
		}
	}
	return lines
}

// Count keeps how much is open at a site now, as the lists have it: for everybody, and
// what each person with an account of their own there sees beyond that.
func (v *View) Count(ctx context.Context, site int64) error {
	conns, err := v.Store.Connections(ctx)
	if err != nil {
		return err
	}
	people, err := v.Store.CountedPeople(ctx, site)
	if err != nil {
		return err
	}
	for i := range conns {
		if c := &conns[i]; c.Site == site && c.Person != 0 {
			people = append(people, c.Person)
		}
	}
	now := time.Now()
	all, err := v.count(ctx, site, 0, now)
	if err != nil {
		return err
	}
	counts := []*keep.OpenCount{all}
	slices.Sort(people)
	for _, person := range slices.Compact(people) {
		c, err := v.count(ctx, site, person, now)
		if err != nil {
			return err
		}
		c.Less(all)
		counts = append(counts, c)
	}
	return v.Store.SaveOpen(ctx, counts...)
}

// count is what person sees of what is open at site.
func (v *View) count(ctx context.Context, site, person int64, now time.Time) (*keep.OpenCount, error) {
	c := &keep.OpenCount{At: now, Site: site, Person: person}
	return c, errors.Join(
		v.countItems(ctx, c, forge.KindPullRequest, &c.Pulls, &c.PullAges), v.countItems(ctx, c, forge.KindIssue, &c.Issues, &c.IssueAges),
		v.countFindings(ctx, c), v.countWaiting(ctx, c),
	)
}

func (v *View) countItems(ctx context.Context, c *keep.OpenCount, kind forge.Kind, n *int, young *[3]int) error {
	all, err := v.Store.OpenItems(ctx, c.Person, kind)
	for i := range all {
		if all[i].Site != c.Site || v.LeavesOut(all[i].Web, &all[i].Item) != 0 {
			continue
		}
		*n++
		if age := slices.IndexFunc(ages[:], func(days int) bool { return c.At.Sub(all[i].Created) < time.Duration(days)*24*time.Hour }); age >= 0 {
			young[age]++
		}
	}
	return err
}

func (v *View) countFindings(ctx context.Context, c *keep.OpenCount) error {
	all, err := v.Store.AllFindings(ctx)
	for i := range all {
		if all[i].Site == c.Site {
			c.Findings[slices.Index(keep.Severities[:], all[i].Severity)]++
		}
	}
	return err
}

func (v *View) countWaiting(ctx context.Context, c *keep.OpenCount) error {
	all, err := v.Store.Needs(ctx, c.Person)
	counted := map[string]bool{}
	for i := range all {
		if all[i].Site == c.Site && all[i].MutedAt.IsZero() && !v.leavesOut(&all[i]) {
			counted[thing(&all[i])+string(all[i].Reason)] = true
		}
	}
	c.Waiting = len(counted)
	return err
}

// keptDays says of a chart what its days are, and how many of them there can be.
const keptDays = " A day begins at midnight in zone, or in the time zone of the settings, and the last one is today, which is not over yet. What is counted is kept for as many days as the settings say, 90 at first."

// stats are the calls for the charts.
func (v *View) stats() ([]httpwire.Endpoint, []httpwire.Binding) {
	row := func(name, path string, query, response reflect.Type, summary, description string) httpwire.Endpoint {
		return httpwire.Endpoint{
			Name: name, Method: http.MethodGet, Path: path, Access: wire.Right(access.RightView), Adapter: adapterName, Codes: []errcode.Code{codeZoneUnknown},
			Query: query, Response: response, Summary: summary, Description: description + keptDays,
		}
	}
	repositories := row("stats.repositories", "/stats/repositories", reflect.TypeFor[RepositoryStatsQuery](), reflect.TypeFor[httpwire.List[RepositoryStats]](), "Count the runs of each repository",
		"How often the workflows of each repository ran and failed, those with the most failures on the default branch first. counted_from says since when, where a site was connected later than the first day.")
	repositories.List = true
	workflows := row("stats.workflows", "/stats/workflows", reflect.TypeFor[WorkflowStatsQuery](), reflect.TypeFor[httpwire.List[WorkflowTimes]](), "Say how long each workflow runs",
		"How long the runs of each workflow took on the default branch and for versions, the slowest first, and how many passed only once they were started again. One with less than three timed runs is left out. GitLab tells no times in its list of runs, so its workflows are missing.")
	workflows.List = true
	return []httpwire.Endpoint{
		row("stats.runs", "/stats/runs", reflect.TypeFor[RunStatsQuery](), reflect.TypeFor[chartdata.BinsFrame](), "Count the runs day by day",
			"A chart of the runs that ended, on the day they began, told apart by result, owner or repository. Where that gives more than five, the smaller ones are together as (others). One started again within eight days counts once, as it went last. The key of an owner or a repository begins with the address of its site, as in github.com/me/app. Runs are counted from eight days before a site was connected on: a day before the first of them is a gap, and read says connected_later where one of the sites came later than the first day, not_kept where what is older has been dropped, and not_read_yet while the last days are still being read for the first time."),
		row("stats.open", "/stats/open", reflect.TypeFor[OpenStatsQuery](), reflect.TypeFor[chartdata.SeriesFrame](), "Count what is open day by day",
			"A chart of the open pull requests, the open issues and what waits, each as it was at the end of a day, as the lists have it for whoever asks, without what a rule leaves out and what is muted. of tells one kind apart instead: pulls and issues by how long ago each was made, findings by how bad they are, where read says not_readable if a site does not show them to an account. A site that cannot be read keeps its last count, and a day on which forge-scout did not run is a gap."),
		row("stats.times", "/stats/times", reflect.TypeFor[TimeStatsQuery](), reflect.TypeFor[chartdata.SeriesFrame](), "Say how long runs take day by day",
			"A chart of how long the runs of a day took on the default branch and for versions: half of them no longer than median, and 95 of 100 no longer than p95. workflow is as stats.workflows has it. A day without a timed run is a gap."),
		repositories, workflows,
	}, []httpwire.Binding{
		httpwire.Bind("stats.runs", v.runStats), httpwire.Bind("stats.open", v.openStats), httpwire.Bind("stats.repositories", v.repositoryStats),
		httpwire.Bind("stats.workflows", v.workflowStats), httpwire.Bind("stats.times", v.timeStats),
	}
}
