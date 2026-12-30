package obs_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/obs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
)

func TestThePage(t *testing.T) {
	at := time.UnixMilli(1_798_000_000_500)
	m := obs.New("4.0.0-test", &obs.Source{
		Conditions: func(context.Context) ([]health.Condition, map[string][]string, error) {
			return []health.Condition{{Code: "store_unavailable", ID: "forge-scout"}}, map[string][]string{"file": {"accounts", "forge-scout"}, "connection": {"home"}}, nil
		},
		Readings: func() []poll.Reading {
			return []poll.Reading{{Connection: "home", Last: at, Deadline: at.Add(time.Hour)}, {Connection: "work"}}
		},
	})
	m.RecordHTTP(httpserver.RequestMetric{Method: "GET", Path: "/api/version", Status: 200, Latency: time.Millisecond})
	m.RecordHTTP(httpserver.RequestMetric{Method: "POST", Path: "unmatched", Status: 403, Refusal: "host_not_allowed"})
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	for _, line := range []string{
		`forge_scout_build_info{version="4.0.0-test"} 1`,
		`forge_scout_condition{code="store_unavailable",id="accounts"} 0`,
		`forge_scout_condition{code="store_unavailable",id="forge-scout"} 1`,
		`forge_scout_condition{code="connection_refused",id="home"} 0`,
		`forge_scout_condition{code="tls_reissue_failed",id=""} 0`,
		`forge_scout_reading_last_success_timestamp_seconds{connection="home"} 1.7980000005e+09`,
		`forge_scout_reading_deadline_timestamp_seconds{connection="home"} 1.7980036005e+09`,
		`forge_scout_reading_deadline_timestamp_seconds{connection="work"} 0`,
		`forge_scout_http_requests_total{code="200",method="GET",refusal="",route="/api/version"} 1`,
		`forge_scout_http_requests_total{code="403",method="POST",refusal="host_not_allowed",route="unmatched"} 1`,
		`forge_scout_http_request_duration_seconds_count 2`,
	} {
		if !strings.Contains(rec.Body.String(), "\n"+line+"\n") {
			t.Errorf("the page lacks %q", line)
		}
	}
}
