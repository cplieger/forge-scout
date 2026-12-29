// Package obs is forge-scout's /metrics page: every series it serves, under the
// forge_scout prefix. No label value names a repository or a person.
package obs

import (
	"net/http"
	"strconv"

	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/measure/v3"
)

// Metrics holds every series.
type Metrics struct {
	registry *measure.Registry
	requests *measure.LabeledCounter
	duration *measure.Histogram
	broken   *measure.LabeledGauge
}

// New registers every series and names the running version.
func New(version string) *Metrics {
	m := &Metrics{
		registry: measure.NewRegistry("forge_scout"),
		requests: measure.NewLabeledCounter("http_requests_total", "HTTP requests by method, route and status.", measure.UnitCount, []string{"method", "path", "status"}),
		duration: measure.NewHistogram("http_request_duration_seconds", "HTTP request latency.", measure.UnitSeconds, measure.WithBuckets(measure.APIBuckets())),
		broken:   measure.NewLabeledGauge("store_open_failed", "1 for a file that did not open at the start, else 0.", measure.UnitNone, []string{"file"}),
	}
	build := measure.NewInfo("build_info", "The running version.", []string{"version"})
	m.registry.MustRegister(m.requests, m.duration, m.broken, build)
	build.Set(version)
	return m
}

// Handler serves the page.
func (m *Metrics) Handler() http.Handler { return m.registry.Handler() }

// RecordHTTP records one completed request, whose method and route httpserver
// bounds.
func (m *Metrics) RecordHTTP(r httpserver.RequestMetric) {
	measure.RecordHTTP(m.requests, m.duration, r.Latency, r.Method, r.Path, strconv.Itoa(r.Status))
}

// SetStoreFile says whether a file of the store opened.
func (m *Metrics) SetStoreFile(name string, opened bool) {
	v := 1.0
	if opened {
		v = 0
	}
	m.broken.Set(v, name)
}
