package view

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/measure/v3"
)

// leftQueue is the number of a chart.
var leftQueue = measure.NewGaugeDesc("left_queue", "Pull requests that left a merge queue, by the day they did.", measure.UnitCount, nil, measure.WithExport(measure.ExportChartdata))

// QueueState is how far a pull request is in its queue.
type QueueState string

// Values lists the states.
func (QueueState) Values() []string {
	out := make([]string, len(forge.PlaceStates))
	for i, s := range forge.PlaceStates {
		out[i] = string(s)
	}
	return out
}

// QueuePlace is where a pull request stands in the merge queue or the train of its
// branch.
type QueuePlace struct {
	EnteredAt time.Time `json:"entered_at"`
	// Branch is the one that the queue merges into.
	Branch    Text       `json:"branch"`
	State     QueueState `json:"state"`
	EnteredBy Text       `json:"entered_by"`
	// Position is 1 for the next to merge, and left out where nobody knows.
	Position Number `json:"position,omitempty"`
	// MergesInMS is how long until it merges as its site guesses, left out where it does
	// not.
	MergesInMS Number `json:"merges_in_ms,omitempty"`
}

func placeOf(p *forge.Place) *QueuePlace {
	if p == nil {
		return nil
	}
	return &QueuePlace{
		EnteredAt: p.Entered, Branch: Text(p.Branch), State: QueueState(p.State), EnteredBy: Text(p.By), Position: Number(p.Position), MergesInMS: Number(p.MergesIn.Milliseconds()),
	}
}

// QueueStates is how many stand in a queue in each state.
type QueueStates struct {
	Waiting     Number `json:"waiting"`
	Checking    Number `json:"checking"`
	Mergeable   Number `json:"mergeable"`
	Unmergeable Number `json:"unmergeable"`
	Locked      Number `json:"locked"`
	Merging     Number `json:"merging"`
	Unknown     Number `json:"unknown"`
}

func (s *QueueStates) of(p forge.PlaceState) *Number {
	switch p {
	case forge.PlaceWaiting:
		return &s.Waiting
	case forge.PlaceChecking:
		return &s.Checking
	case forge.PlaceMergeable:
		return &s.Mergeable
	case forge.PlaceUnmergeable:
		return &s.Unmergeable
	case forge.PlaceLocked:
		return &s.Locked
	case forge.PlaceMerging:
		return &s.Merging
	}
	return &s.Unknown
}

// Queue is a merge queue or a train.
type Queue struct {
	// OldestAt is when the one joined that stands there for the longest, left out where
	// none does.
	OldestAt   *time.Time `json:"oldest_at,omitempty"`
	Site       Text       `json:"site"`
	Repository Text       `json:"repository"`
	Branch     Text       `json:"branch"`
	// InLine is how many stand there, and States how far they are.
	InLine Number      `json:"in_line"`
	States QueueStates `json:"states"`
	// ReadAt is when forge-scout looked last, left out where none stands there: a site
	// that is away keeps its places as they were.
	ReadAt *time.Time `json:"read_at,omitempty"`
	// Merged and Dropped are how many left it in the last 24 hours.
	Merged  Number `json:"merged"`
	Dropped Number `json:"dropped"`
}

// QueueQuery chooses among queues.
type QueueQuery struct {
	Of
	httpwire.Page
}

// queueRows adds up each queue, the longest first.
func (v *View) queueRows(in []keep.ListedPlace, left []keep.Departure, q *Of) []Queue {
	at := map[[3]string]*Queue{}
	row := func(of *keep.At, branch string) *Queue {
		if v.Unread(of.Web, &forge.Repo{Path: of.Repo}) || !q.covers(Text(of.Repo), Text(branch)) {
			return &Queue{}
		}
		k := [3]string{of.Web, of.Repo, branch}
		if at[k] == nil {
			at[k] = &Queue{Site: Text(of.Web), Repository: Text(of.Repo), Branch: Text(branch)}
		}
		return at[k]
	}
	for i := range in {
		p := &in[i]
		r := row(&p.At, p.Branch)
		r.InLine++
		*r.States.of(p.State)++
		r.OldestAt, r.ReadAt = earlier(r.OldestAt, &p.Entered), earlier(r.ReadAt, &p.Asked)
	}
	for i := range left {
		if r := row(&left[i].At, left[i].Branch); left[i].Merged {
			r.Merged++
		} else {
			r.Dropped++
		}
	}
	rows := make([]Queue, 0, len(at))
	for _, r := range at {
		rows = append(rows, *r)
	}
	slices.SortFunc(rows, func(a, b Queue) int {
		return cmp.Or(cmp.Compare(b.InLine, a.InLine), alphabetic(a.Repository, b.Repository), alphabetic(a.Branch, b.Branch), alphabetic(a.Site, b.Site))
	})
	return rows
}

// earlier is the first of two times, the second where there is no first.
func earlier(a, b *time.Time) *time.Time {
	if a == nil || b.Before(*a) {
		return b
	}
	return a
}

func (v *View) queues(ctx context.Context, c httpwire.Call[none, QueueQuery, none, none]) (l httpwire.List[Queue], _ error) {
	person, _ := v.Caller(ctx)
	in, left, err := v.Store.Queues(ctx, person, time.Now().Add(-24*time.Hour))
	if err != nil {
		return l, err
	}
	return wire.Short(&c, v.queueRows(in, left, &c.Query.Of), func(q *Queue) string {
		return string(q.Site) + " " + string(q.Repository) + " " + string(q.Branch)
	})
}

// QueueStatsQuery is which departures to count.
type QueueStatsQuery struct {
	Counted
	Owner      Text `json:"owner,omitempty"`
	Repository Text `json:"repository,omitempty"`
}

func (v *View) queueStats(ctx context.Context, c httpwire.Call[none, QueueStatsQuery, none, none]) (f chartdata.BinsFrame, _ error) {
	bounds, err := v.bounds(&c.Query.Counted)
	if err != nil {
		return f, err
	}
	person, _ := v.Caller(ctx)
	_, left, err := v.Store.Queues(ctx, person, bounds[0])
	if err != nil {
		return f, err
	}
	counts, err := v.Store.OpenCounts(ctx, 0, bounds[0])
	if err != nil {
		return f, err
	}
	of := Of{Owner: c.Query.Owner, Repository: c.Query.Repository}
	left = slices.DeleteFunc(left, func(d keep.Departure) bool {
		return c.Query.Site != "" && !same(c.Query.Site, Text(d.Web)) || !of.covers(Text(d.Repo)) || v.Unread(d.Web, &forge.Repo{Path: d.Repo})
	})
	counts = slices.DeleteFunc(counts, func(o keep.OpenCount) bool { return c.Query.Site != "" && !same(c.Query.Site, Text(o.Web)) })
	lines, read := departed(left, bounds), measure.Read{State: measure.ReadComplete}
	if unwatched(lines, bounds, counts) {
		read = measure.Read{State: measure.ReadPartial, Reason: notWatched}
	}
	return chartdata.NewBinsFrame(leftQueue, chartdata.AxisTime, dayBins(bounds), lines, chartdata.WithOpen(true), chartdata.WithRead(read))
}

// notWatched is why a chart lacks days: forge-scout did not run then, or read no site.
const notWatched = "not_watched"

// unwatched makes each day a gap on which nothing was counted at any site, and reports
// whether there is one. Nobody saw what left a queue then.
func unwatched(lines []chartdata.Series, bounds []time.Time, counts []keep.OpenCount) (gaps bool) {
	for day := range len(bounds) - 1 {
		if slices.ContainsFunc(counts, func(o keep.OpenCount) bool { return !o.At.Before(bounds[day]) && o.At.Before(bounds[day+1]) }) {
			continue
		}
		gaps = true
		for i := range lines {
			lines[i].Values[day] = math.NaN()
		}
	}
	return gaps
}

// departed counts left by the days between bounds.
func departed(left []keep.Departure, bounds []time.Time) []chartdata.Series {
	merged, dropped := make([]float64, len(bounds)-1), make([]float64, len(bounds)-1)
	for i := range left {
		day, exact := slices.BinarySearchFunc(bounds, left[i].Left, time.Time.Compare)
		if !exact {
			day--
		}
		if day < 0 || day >= len(merged) {
			continue
		}
		if left[i].Merged {
			merged[day]++
		} else {
			dropped[day]++
		}
	}
	return []chartdata.Series{{Key: "merged", Values: merged}, {Key: "dropped", Values: dropped}}
}

// queueing are the calls about merge queues.
func (v *View) queueing() ([]httpwire.Endpoint, []httpwire.Binding) {
	return []httpwire.Endpoint{
		{
			Name: "queues.list", Method: http.MethodGet, Path: "/queues", Access: wire.Right(access.RightView), List: true, Adapter: adapterName, Searches: []string{fieldRepository, "branch"},
			Query: reflect.TypeFor[QueueQuery](), Response: reflect.TypeFor[httpwire.List[Queue]](), Summary: "List the merge queues",
			Description: "One row for each merge queue of GitHub and each merge train of GitLab in which a pull request stands now or stood in the last 24 hours, the longest first. pulls.list says of each pull request where it stands. A queue that nobody uses is not here." + others,
		}, {
			Name: "stats.queues", Method: http.MethodGet, Path: "/stats/queues", Access: wire.Right(access.RightView), Adapter: adapterName, Codes: []errcode.Code{codeZoneUnknown},
			Query: reflect.TypeFor[QueueStatsQuery](), Response: reflect.TypeFor[chartdata.BinsFrame](), Summary: "Count what left the queues day by day",
			Description: "A chart of the pull requests that left a merge queue or a train on each day: merged, or dropped because a check failed, somebody pushed or somebody took them out. forge-scout sees it at its next look, a few minutes later. A day on which forge-scout did not look is a gap, and read says not_watched then." + keptDays,
		},
	}, []httpwire.Binding{httpwire.Bind("queues.list", v.queues), httpwire.Bind("stats.queues", v.queueStats)}
}
