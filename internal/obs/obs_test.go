package obs_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/obs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/measure/v3"
)

func TestThePage(t *testing.T) {
	at := time.UnixMilli(1_798_000_000_500)
	failed := measure.NewErrorsLogged()
	failed.Inc("app.names.unchanged")
	m := obs.New("4.0.0-test", &obs.Source{
		Failed: failed,
		Conditions: func(context.Context) ([]health.Condition, map[string][]string, error) {
			return []health.Condition{{Code: "store_unavailable", ID: "forge-scout"}}, map[string][]string{"store_file": {"accounts", "forge-scout"}, "connection": {"home"}}, nil
		},
		Readings: func() []poll.Reading {
			budget := forgeapi.BudgetState{Pools: []forgeapi.PoolState{{Name: "core", Remaining: 4000, Limit: 5000}}, ReadCache: forgeapi.ReadCacheState{Hits: 5, Misses: 6, Saved: 4}}
			return []poll.Reading{{Connection: "home", Last: at, Deadline: at.Add(time.Hour), Took: 90 * time.Second, Budget: budget}, {Connection: "work"}}
		},
		Taken: func() map[half.Taken]int {
			return map[half.Taken]int{{Connection: "home", Pool: "core", Operation: "ListRuns"}: 17, {Connection: "removed", Pool: "core", Operation: "ListRuns"}: 3}
		},
	})
	m.RecordHTTP(httpserver.RequestMetric{Method: "GET", Path: "/api/version", Status: 200, Latency: time.Millisecond})
	m.RecordHTTP(httpserver.RequestMetric{Method: "POST", Path: "unmatched", Status: 403, Refusal: "host_not_allowed"})
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	for _, line := range []string{
		`forge_scout_build_info{version="4.0.0-test"} 1`,
		`forge_scout_errors_logged_total{event="app.names.unchanged"} 1`,
		`forge_scout_condition{code="store_unavailable",id="accounts"} 0`,
		`forge_scout_condition{code="store_unavailable",id="forge-scout"} 1`,
		`forge_scout_condition{code="connection_refused",id="home"} 0`,
		`forge_scout_condition{code="tls_reissue_failed",id=""} 0`,
		`forge_scout_reading_last_success_timestamp_seconds{connection="home"} 1.7980000005e+09`,
		`forge_scout_reading_deadline_timestamp_seconds{connection="home"} 1.7980036005e+09`,
		`forge_scout_reading_deadline_timestamp_seconds{connection="work"} 0`,
		`forge_scout_reading_last_duration_seconds{connection="home"} 90`,
		`forge_scout_site_allowance_remaining{connection="home",pool="core"} 4000`,
		`forge_scout_site_allowance_limit{connection="home",pool="core"} 5000`,
		`forge_scout_site_cached_reads_total{answer="unchanged",connection="home"} 5`,
		`forge_scout_site_cached_reads_total{answer="full",connection="home"} 6`,
		`forge_scout_site_requests_saved_total{connection="home"} 4`,
		`forge_scout_site_requests_total{connection="home",operation="ListRuns",pool="core"} 17`,
		`forge_scout_http_requests_total{code="200",method="GET",refusal="",route="/api/version"} 1`,
		`forge_scout_http_requests_total{code="403",method="POST",refusal="host_not_allowed",route="unmatched"} 1`,
		`forge_scout_http_request_duration_seconds_count 2`,
	} {
		if !strings.Contains(rec.Body.String(), "\n"+line+"\n") {
			t.Errorf("the page lacks %q", line)
		}
	}
	if strings.Contains(rec.Body.String(), "removed") {
		t.Error("the page names a connection that is gone")
	}
}
