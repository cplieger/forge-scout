package obs_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/forge-scout/internal/obs"
	"github.com/cplieger/go/httpserver/v3"
)

func TestThePage(t *testing.T) {
	m := obs.New("4.0.0-test")
	m.SetStoreFile("accounts", true)
	m.SetStoreFile("forge-scout", false)
	m.RecordHTTP(httpserver.RequestMetric{Method: "GET", Path: "GET /api/version", Status: 200, Latency: time.Millisecond})
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	for _, line := range []string{
		`forge_scout_build_info{version="4.0.0-test"} 1`,
		`forge_scout_store_open_failed{file="accounts"} 0`,
		`forge_scout_store_open_failed{file="forge-scout"} 1`,
		`forge_scout_http_requests_total{method="GET",path="GET /api/version",status="200"} 1`,
		`forge_scout_http_request_duration_seconds_count 1`,
	} {
		if !strings.Contains(rec.Body.String(), "\n"+line+"\n") {
			t.Errorf("the page lacks %q", line)
		}
	}
}
