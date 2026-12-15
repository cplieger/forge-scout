// Package server is the product listener's handler: the routes under the
// middleware every request passes, the host check among them.
package server

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/cplieger/go/httpserver/v3"
)

// csp is the page policy: everything from forge-scout's own origin, no
// inline script or style, no framing, and no image from a forge's CDN.
const csp = "default-src 'self'; img-src 'self'; connect-src 'self'; frame-ancestors 'none'"

// Config is what Handler serves. Every field is required.
type Config struct {
	// UI answers every path no other route takes.
	UI http.Handler
	// Hosts is the host check, from HostPolicy.
	Hosts *httpserver.HostPolicy
	// Record takes each completed request's metric.
	Record func(httpserver.RequestMetric)
	// Logger takes the access lines, host refusals and recovered panics.
	Logger *slog.Logger
}

// Handler returns the product listener's handler: an access line and a
// metric for every request, a recovered panic answered 500, a Host the
// policy refuses answered 403 host_not_allowed, a path that is not canonical
// answered 400 non_canonical_path, and the security headers.
func Handler(c *Config) (http.Handler, error) {
	switch {
	case c.UI == nil:
		return nil, errors.New("server: no UI handler")
	case c.Hosts == nil:
		return nil, errors.New("server: no host policy")
	case c.Record == nil:
		return nil, errors.New("server: no metric hook")
	case c.Logger == nil:
		return nil, errors.New("server: no logger")
	}
	mux := http.NewServeMux()
	mux.Handle("/", c.UI)
	return httpserver.Chain(mux,
		httpserver.Logging(httpserver.WithLogger(c.Logger), httpserver.WithRecordRouteMetric(c.Record)),
		httpserver.Recoverer(httpserver.WithRecoverLogger(c.Logger)),
		c.Hosts.Middleware(),
		httpserver.CanonicalPaths(nil),
		httpserver.SecurityHeaders(httpserver.WithCSP(csp)),
	), nil
}

// HostPolicy builds the host check every listener applies, over the
// entries of the setting named setting: a request from this host's own
// network stack is admitted, and so are localhost, which a browser on the
// machine publishing the port sends, and any IP-literal Host, since a LAN
// browser reaches the container by its address and a rebinding attack needs
// a name. An entry no Host can match is dropped, and its position answered.
func HostPolicy(setting string, entries []string, logger *slog.Logger) (*httpserver.HostPolicy, httpserver.HostSettingRefusals) {
	// localhost goes after the operator's entries, so a dropped position
	// counts only theirs.
	return httpserver.ParseHostSetting(setting, slices.Concat(entries, []string{"localhost"}),
		httpserver.WithLoopbackExempt(true), httpserver.WithIPLiteralHosts(true), httpserver.WithHostAllowlistLogger(logger))
}
