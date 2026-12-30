package view

import (
	"cmp"
	"context"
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
	openNow   = measure.NewGaugeDesc("open", "What was open at the end of a day.", measure.UnitCount, nil, measure.WithExport(measure.ExportChartdata))
)

const (
	// mostSeries is how many values the runs of a day are told apart by; the rest is
	// others.
	mostSeries = 5
	// othersKey is no repository's name and no result.
	othersKey = "(others)"
	usualDays = 30
)

// StatDays is how many days are counted.
type StatDays int32

// Range is up to as long as what is counted is kept.
func (StatDays) Range() (lo, hi int64) { return 1, int64(keep.HistoryLife / (24 * time.Hour)) }

// Counted says which days, and whose.
type Counted struct {
	// Days are the last ones, today among them, 30 where it is left out.
	Days StatDays `json:"days,omitempty"`
	// Zone is whose midnight a day begins at, by its IANA name such as Europe/Paris,
	// UTC where it is left out.
	Zone Text `json:"zone,omitempty"`
	Site Text `json:"site,omitempty"`
}

// bounds are the first moments of the days, and of tomorrow.
func (c *Counted) bounds(now time.Time) ([]time.Time, error) {
	zone, err := time.LoadLocation(string(c.Zone))
	if err != nil || c.Zone == "Local" {
		return nil, &httpwire.Error{Code: codeZoneUnknown, Message: "there is no time zone of this name"}
	}
	return chartdata.LastDays(now, zone, int(cmp.Or(c.Days, usualDays))), nil
}

// SplitBy is what the runs of a day are told apart by.
type SplitBy string

// The ways.
const (
	byResult     SplitBy = "result"
	byOwner      SplitBy = "owner"
	byRepository SplitBy = "repository"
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

// notCountedYet is why what is counted lacks something: a connection was made later than
// the first of the days.
const notCountedYet = "connected_later"

// runsRead is whether the runs since first were read whole at every connection to site,
// or at every one at all.
func (v *View) runsRead(ctx context.Context, site Text, first time.Time) (measure.Read, error) {
	all, err := v.Store.Connections(ctx)
	if err != nil {
		return measure.Read{}, err
	}
	all = slices.DeleteFunc(all, func(c keep.Connection) bool { return site != "" && !same(site, Text(c.Web)) })
	for i := range all {
		reads, err := v.Store.Reads(ctx, all[i].ID)
		if err != nil {
			return measure.Read{}, err
		}
		if reads[keep.DaysOfRuns].FirstWhole.IsZero() {
			return measure.Read{State: measure.ReadPartial, Reason: string(notReadYet)}, nil
		}
	}
	if slices.ContainsFunc(all, func(c keep.Connection) bool { return keep.RunsFrom(c.Created).After(first) }) {
		return measure.Read{State: measure.ReadPartial, Reason: notCountedYet}, nil
	}
	return measure.Read{State: measure.ReadComplete}, nil
}

func (v *View) runStats(ctx context.Context, c httpwire.Call[none, RunStatsQuery, none, none]) (f chartdata.BinsFrame, _ error) {
	bounds, err := c.Query.bounds(time.Now())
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
	maps.DeleteFunc(from, func(web string, _ time.Time) bool { return c.Query.Site != "" && !same(c.Query.Site, Text(web)) })
	uncounted(lines, bounds, from)
	return chartdata.NewBinsFrame(runsEnded, chartdata.AxisTime, dayBins(bounds), lines, chartdata.WithOpen(true), chartdata.WithRead(read))
}

// uncounted makes each day a gap that ended before the first of from.
func uncounted(lines []chartdata.Series, bounds []time.Time, from map[string]time.Time) {
	for day := range len(bounds) - 1 {
		for _, t := range from {
			if t.Before(bounds[day+1]) {
				return
			}
		}
		for i := range lines {
			lines[i].Values[day] = math.NaN()
		}
	}
}

func (v *View) repositoryStats(ctx context.Context, c httpwire.Call[none, RepositoryStatsQuery, none, none]) (l httpwire.List[RepositoryStats], _ error) {
	bounds, err := c.Query.bounds(time.Now())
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

func (v *View) openStats(ctx context.Context, c httpwire.Call[none, OpenStatsQuery, none, none]) (f chartdata.SeriesFrame, _ error) {
	bounds, err := c.Query.bounds(time.Now())
	if err != nil {
		return f, err
	}
	all, err := v.Store.OpenCounts(ctx, bounds[0])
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
	x := make([]float64, len(bounds)-1)
	for i := range x {
		x[i] = float64(bounds[i].UnixMilli())
	}
	return chartdata.NewSeriesFrame(openNow, x, openLines(all, bounds, still), chartdata.WithOpen(true))
}

func pullsOf(o *keep.OpenCount) int   { return o.Pulls }
func issuesOf(o *keep.OpenCount) int  { return o.Issues }
func waitingOf(o *keep.OpenCount) int { return o.Waiting }

// openLines are what was open at the end of each day, added over the sites: the last
// count of each until then. One whose site is no longer in still ends with its last
// count, and a day on which nothing was counted anywhere is a gap.
func openLines(all []keep.OpenCount, bounds []time.Time, still map[int64]bool) []chartdata.Series {
	n := len(bounds) - 1
	lines := []chartdata.Series{{Key: "pulls"}, {Key: "issues"}, {Key: "waiting"}}
	for i := range lines {
		lines[i].Values = slices.Repeat([]float64{math.NaN()}, n)
	}
	last, ends := map[int64]*keep.OpenCount{}, map[int64]time.Time{}
	for i := range all {
		ends[all[i].Site] = all[i].At
	}
	for day := range n {
		var newest time.Time
		for ; len(all) > 0 && all[0].At.Before(bounds[day+1]); all = all[1:] {
			last[all[0].Site], newest = &all[0], all[0].At
		}
		if newest.Before(bounds[day]) {
			continue
		}
		maps.DeleteFunc(last, func(site int64, _ *keep.OpenCount) bool { return !still[site] && ends[site].Before(bounds[day]) })
		for i, of := range []func(*keep.OpenCount) int{pullsOf, issuesOf, waitingOf} {
			lines[i].Values[day] = 0
			for _, o := range last {
				lines[i].Values[day] += float64(of(o))
			}
		}
	}
	return lines
}

// Count keeps how much is open at a site now, as the lists have it.
func (v *View) Count(ctx context.Context, site int64) error {
	c := keep.OpenCount{At: time.Now(), Site: site}
	for kind, n := range map[forge.Kind]*int{forge.KindPullRequest: &c.Pulls, forge.KindIssue: &c.Issues} {
		all, err := v.Store.OpenItems(ctx, kind)
		if err != nil {
			return err
		}
		for i := range all {
			if all[i].Site == site && !v.LeavesOut(&all[i].Item) {
				*n++
			}
		}
	}
	all, err := v.Store.Needs(ctx)
	if err != nil {
		return err
	}
	for i := range all {
		if all[i].Site == site && all[i].MutedAt.IsZero() && !v.leavesOut(&all[i]) {
			c.Waiting++
		}
	}
	return v.Store.SaveOpen(ctx, &c)
}

// stats are the calls for the charts.
func (v *View) stats() ([]httpwire.Endpoint, []httpwire.Binding) {
	const kept = " A day begins at midnight in zone, and the last one is today, which is not over yet. What is counted is kept for 90 days."
	row := func(name, path string, query, response reflect.Type, summary, description string) httpwire.Endpoint {
		return httpwire.Endpoint{
			Name: name, Method: http.MethodGet, Path: path, Access: wire.Right(access.RightView), Adapter: adapterName, Codes: []errcode.Code{codeZoneUnknown},
			Query: query, Response: response, Summary: summary, Description: description + kept,
		}
	}
	repositories := row("stats.repositories", "/stats/repositories", reflect.TypeFor[RepositoryStatsQuery](), reflect.TypeFor[httpwire.List[RepositoryStats]](), "Count the runs of each repository",
		"How often the workflows of each repository ran and failed, those with the most failures on the default branch first. counted_from says since when, where a site was connected later than the first day.")
	repositories.List = true
	return []httpwire.Endpoint{
		row("stats.runs", "/stats/runs", reflect.TypeFor[RunStatsQuery](), reflect.TypeFor[chartdata.BinsFrame](), "Count the runs day by day",
			"A chart of the runs that ended, on the day they began, told apart by result, owner or repository. Where that gives more than five, the smaller ones are together as (others). One started again within eight days counts once, as it went last. The key of an owner or a repository begins with the address of its site, as in github.com/me/app. Runs are counted from eight days before a site was connected on: a day before the first of them is a gap, and read says connected_later where one of the sites came later than the first day, and not_read_yet while the last days are still being read for the first time."),
		row("stats.open", "/stats/open", reflect.TypeFor[OpenStatsQuery](), reflect.TypeFor[chartdata.SeriesFrame](), "Count what is open day by day",
			"A chart of the open pull requests, the open issues and what waits, each as it was at the end of a day, without what a rule leaves out and what is muted. A site that cannot be read keeps its last count, and a day on which forge-scout did not run is a gap."),
		repositories,
	}, []httpwire.Binding{
		httpwire.Bind("stats.runs", v.runStats), httpwire.Bind("stats.open", v.openStats), httpwire.Bind("stats.repositories", v.repositoryStats),
	}
}
