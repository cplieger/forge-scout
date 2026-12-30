// Package obs is forge-scout's /metrics page: every series it serves, under the
// forge_scout prefix. No label value names a repository or a person.
package obs

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/measure/v3"
)

// Reading is when a connection was read last, and when its next round has ended at
// the latest, zero where none comes by itself.
type Reading struct {
	Last, Deadline time.Time
	Connection     string
}

// Source is what the page reads when somebody asks for it.
type Source struct {
	// Conditions are what is wrong, with the ids of everything a code can be about.
	Conditions func(ctx context.Context) ([]health.Condition, map[string][]string, error)
	Readings   func(ctx context.Context) ([]Reading, error)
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
	m.registry.MustRegister(m.requests, m.duration, build, conditions(src), readings(src))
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
	last := measure.NewGaugeDesc("reading_last_success_timestamp_seconds", "When something was read last through this connection, 0 before the first time.", measure.UnitSeconds, []string{"connection"})
	deadline := measure.NewGaugeDesc("reading_deadline_timestamp_seconds", "By when the next reading through this connection has ended, 0 where none comes by itself.", measure.UnitSeconds, []string{"connection"})
	seconds := func(t time.Time) float64 {
		if t.IsZero() {
			return 0
		}
		return float64(t.UnixMilli()) / 1000
	}
	return measure.NewCollector(func(ctx context.Context, e *measure.Emitter) error {
		all, err := src.Readings(ctx)
		if err != nil {
			return err
		}
		for _, r := range all {
			e.Emit(last, seconds(r.Last), r.Connection)
			e.Emit(deadline, seconds(r.Deadline), r.Connection)
		}
		return nil
	}, last, deadline)
}

// Handler serves the page.
func (m *Metrics) Handler() http.Handler { return m.registry.Handler() }

// RecordHTTP records one completed request, whose method and route httpserver
// bounds.
func (m *Metrics) RecordHTTP(r httpserver.RequestMetric) {
	measure.RecordHTTP(m.requests, m.duration, r.Latency, r.Method, r.Path, strconv.Itoa(r.Status), string(r.Refusal))
}
