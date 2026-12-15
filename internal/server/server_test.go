package server_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cplieger/forge-scout/internal/server"
	"github.com/cplieger/go/httpserver/v3"
)

// recorder keeps every metric the handler records.
type recorder struct {
	mu   sync.Mutex
	seen []httpserver.RequestMetric
}

func (r *recorder) record(m httpserver.RequestMetric) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, m)
}

func (r *recorder) metrics() []httpserver.RequestMetric {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.seen)
}

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

func policy(t *testing.T, allowed ...string) *httpserver.HostPolicy {
	t.Helper()
	p, dropped := server.HostPolicy("ALLOWED_HOSTS", allowed, discard())
	if len(dropped.Setting) > 0 {
		t.Fatalf("HostPolicy dropped %v", dropped.Setting)
	}
	return p
}

func handler(t *testing.T, ui http.Handler, rec *recorder) http.Handler {
	t.Helper()
	h, err := server.Handler(&server.Config{UI: ui, Hosts: policy(t, "scout.example"), Record: rec.record, Logger: discard()})
	if err != nil {
		t.Fatalf("Handler: %v", err)
	}
	return h
}

func code(t *testing.T, body io.Reader) string {
	t.Helper()
	var env httpserver.ErrorResponse
	if err := json.NewDecoder(body).Decode(&env); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	return string(env.Code)
}

var teapot = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })

func TestHandlerRefusesMissingField(t *testing.T) {
	t.Parallel()
	full := func() server.Config {
		return server.Config{UI: teapot, Hosts: policy(t), Record: func(httpserver.RequestMetric) {}, Logger: discard()}
	}
	cases := map[string]func(*server.Config){
		"no UI":     func(c *server.Config) { c.UI = nil },
		"no hosts":  func(c *server.Config) { c.Hosts = nil },
		"no record": func(c *server.Config) { c.Record = nil },
		"no logger": func(c *server.Config) { c.Logger = nil },
	}
	for name, unset := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := full()
			unset(&c)
			if h, err := server.Handler(&c); err == nil || h != nil {
				t.Errorf("Handler = %v, %v; want nil and an error", h, err)
			}
		})
	}
}

func TestHandlerServesAdmittedHosts(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"localhost", "localhost:29242", "scout.example", "SCOUT.example:443", "192.168.1.20:29242", "[fd00::20]:29242"} {
		t.Run(host, func(t *testing.T) {
			t.Parallel()
			rec := &recorder{}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/anything", http.NoBody)
			req.Host = host
			w := httptest.NewRecorder()
			handler(t, teapot, rec).ServeHTTP(w, req)
			if w.Code != http.StatusTeapot {
				t.Errorf("status = %d, want %d", w.Code, http.StatusTeapot)
			}
			if got := w.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'self'") || !strings.Contains(got, "frame-ancestors 'none'") {
				t.Errorf("Content-Security-Policy = %q", got)
			}
			if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
			want := []httpserver.RequestMetric{{Method: http.MethodGet, Path: "/", Status: http.StatusTeapot}}
			got := rec.metrics()
			for i := range got {
				got[i].Latency = 0
			}
			if !slices.Equal(got, want) {
				t.Errorf("metrics = %+v, want %+v", got, want)
			}
		})
	}
}

func TestHandlerRefusesOtherHost(t *testing.T) {
	t.Parallel()
	rec := &recorder{}
	called := false
	ui := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true })
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	req.Host = "evil.example"
	w := httptest.NewRecorder()
	handler(t, ui, rec).ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", w.Code)
	}
	if got := code(t, w.Body); got != "host_not_allowed" {
		t.Errorf("code = %q, want host_not_allowed", got)
	}
	if called {
		t.Error("the UI handler ran for a refused host")
	}
	if got := rec.metrics(); len(got) != 1 || got[0].Status != http.StatusForbidden {
		t.Errorf("metrics = %+v, want one 403", got)
	}
}

// TestHandlerRefusesNonCanonicalPath answers a path ServeMux would clean,
// or one holding an encoded dot segment, 400 before the UI runs.
func TestHandlerRefusesNonCanonicalPath(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"//settings", "/a/../b", "/a/%2e%2e/b"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://scout.example"+path, http.NoBody)
			w := httptest.NewRecorder()
			handler(t, teapot, &recorder{}).ServeHTTP(w, req)
			if w.Code != http.StatusBadRequest || code(t, w.Body) != "non_canonical_path" {
				t.Errorf("%s = %d, want 400 non_canonical_path", path, w.Code)
			}
		})
	}
}

func TestHandlerRecoversPanic(t *testing.T) {
	t.Parallel()
	rec := &recorder{}
	ui := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	req.Host = "localhost"
	w := httptest.NewRecorder()
	handler(t, ui, rec).ServeHTTP(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
	if got := code(t, w.Body); got != "internal_error" {
		t.Errorf("code = %q, want internal_error", got)
	}
	if got := rec.metrics(); len(got) != 1 || got[0].Status != http.StatusInternalServerError {
		t.Errorf("metrics = %+v, want one 500", got)
	}
}

// TestHostPolicyDropsBadEntries drops an entry no Host can match and
// answers its position, keeping the setting's blank entries in the count.
func TestHostPolicyDropsBadEntries(t *testing.T) {
	t.Parallel()
	p, dropped := server.HostPolicy("ALLOWED_HOSTS", []string{"ok.example", "", "bad host", "a..b"}, discard())
	if want := []int{2, 3}; !slices.Equal(dropped.Setting, want) {
		t.Errorf("dropped = %v, want positions %v", dropped.Setting, want)
	}
	for host, want := range map[string]bool{"ok.example": true, "localhost": true, "192.0.2.1": true, "other.example": false} {
		r := httptest.NewRequest(http.MethodGet, "http://"+host+"/", nil)
		r.RemoteAddr = "192.0.2.50:1234"
		if got := p.Allows(r); got != want {
			t.Errorf("Host %s admitted %v, want %v", host, got, want)
		}
	}
}
