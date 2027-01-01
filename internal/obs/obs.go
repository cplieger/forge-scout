// Package obs is forge-scout's /metrics page: every series it serves, under the
// forge_scout prefix. No label value names a repository or a person.
package obs

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/measure/v3"
)

// The labels of what is told for each connection and each limit of its site.
const byConnection, byPool = "connection", "pool"

// Source is what the page reads when somebody asks for it.
type Source struct {
	// Conditions are what is wrong, with the ids of everything a code can be about.
	Conditions func(ctx context.Context) ([]health.Condition, map[string][]string, error)
	Readings   func() []poll.Reading
	// Taken is what the requests to the sites took of what they allow.
	Taken func() map[half.Taken]int
	// Failed counts the lines that the app logs at ERROR.
	Failed *measure.LabeledCounter
	// More are the figures of the libraries, of the store and of the backups.
	More []*measure.Collector
}

// Metrics holds every series.
type Metrics struct {
	registry *measure.Registry
	requests *measure.LabeledCounter
	duration *measure.Histogram
}

// New registers every series and names the running version.
func New(version string, src *Source) *Metrics {
	m := &Metrics{
		registry: measure.NewRegistry("forge_scout"),
		requests: measure.NewLabeledCounter("http_requests_total", "HTTP requests by method, route, status and why one was refused before it reached a call.", measure.UnitCount, []string{"method", "route", "code", "refusal"}),
		duration: measure.NewHistogram("http_request_duration_seconds", "HTTP request latency.", measure.UnitSeconds, measure.WithBuckets(measure.APIBuckets())),
	}
	build := measure.NewInfo("build_info", "The running version.", []string{"version"})
	m.registry.MustRegister(m.requests, m.duration, build, src.Failed, conditions(src), readings(src), requests(src))
	for _, more := range src.More {
		m.registry.MustRegister(more)
	}
	build.Set(version)
	return m
}

func conditions(src *Source) *measure.Collector {
	d := measure.NewGaugeDesc("condition", "1 while the condition with this code and instance id is active, 0 otherwise.", measure.UnitNone, []string{"code", "id"})
	return measure.NewCollector(func(ctx context.Context, e *measure.Emitter) error {
		active, things, err := src.Conditions(ctx)
		if err != nil {
			return err
		}
		for _, s := range status.Codes.Series(active, things) {
			v := 0.0
			if s.Active {
				v = 1
			}
			e.Emit(d, v, s.Code, s.ID)
		}
		return nil
	}, d)
}

func readings(src *Source) *measure.Collector {
	last := measure.NewGaugeDesc("reading_last_success_timestamp_seconds", "When something was read last through this connection, 0 before the first time.", measure.UnitSeconds, []string{byConnection})
	deadline := measure.NewGaugeDesc("reading_deadline_timestamp_seconds", "By when the reading under way through this connection, or the next one, has ended, 0 where none comes by itself.", measure.UnitSeconds, []string{byConnection})
	took := measure.NewGaugeDesc("reading_last_duration_seconds", "How long the last reading of everything through this connection took, 0 before the first.", measure.UnitSeconds, []string{byConnection})
	left := measure.NewGaugeDesc("site_allowance_remaining", "What the site said last is left of what it allows the account, for every program that uses it.", measure.UnitCount, []string{byConnection, byPool})
	limit := measure.NewGaugeDesc("site_allowance_limit", "What the site allows the account, 0 where it did not say.", measure.UnitCount, []string{byConnection, byPool})
	cached := measure.NewCounterDesc("site_cached_reads_total", "Reads that forge-scout held an answer for or could have: the site said that it is unchanged, or answered in full.", measure.UnitCount, []string{byConnection, "answer"})
	saved := measure.NewCounterDesc("site_requests_saved_total", "Unchanged answers that the site did not count.", measure.UnitCount, []string{byConnection})
	seconds := func(t time.Time) float64 {
		if t.IsZero() {
			return 0
		}
		return float64(t.UnixMilli()) / 1000
	}
	return measure.NewCollector(func(_ context.Context, e *measure.Emitter) error {
		for _, r := range src.Readings() {
			e.Emit(last, seconds(r.Last), r.Connection)
			e.Emit(deadline, seconds(r.Deadline), r.Connection)
			e.Emit(took, r.Took.Seconds(), r.Connection)
			for _, p := range r.Budget.Pools {
				e.Emit(left, float64(p.Remaining), r.Connection, p.Name)
				e.Emit(limit, float64(p.Limit), r.Connection, p.Name)
			}
			e.Emit(cached, float64(r.Budget.ReadCache.Hits), r.Connection, "unchanged")
			e.Emit(cached, float64(r.Budget.ReadCache.Misses), r.Connection, "full")
			e.Emit(saved, float64(r.Budget.ReadCache.Saved), r.Connection)
		}
		return nil
	}, last, deadline, took, left, limit, cached, saved)
}

func requests(src *Source) *measure.Collector {
	d := measure.NewCounterDesc("site_requests_total", "What forge-scout's own requests took of what a site allows, in the site's unit: requests, or points for a query.", measure.UnitCount, []string{byConnection, byPool, "operation"})
	return measure.NewCollector(func(_ context.Context, e *measure.Emitter) error {
		here := map[string]bool{}
		for _, r := range src.Readings() {
			here[r.Connection] = true
		}
		for of, n := range src.Taken() {
			if here[of.Connection] { // not of one that was removed
				e.Emit(d, float64(n), of.Connection, of.Pool, of.Operation)
			}
		}
		return nil
	}, d)
}

// Handler serves the page.
func (m *Metrics) Handler() http.Handler { return m.registry.Handler() }

// RecordHTTP records one completed request, whose method and route httpserver
// bounds.
func (m *Metrics) RecordHTTP(r httpserver.RequestMetric) {
	measure.RecordHTTP(m.requests, m.duration, r.Latency, r.Method, r.Path, strconv.Itoa(r.Status), string(r.Refusal))
}
