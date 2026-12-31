// Package server binds forge-scout's three ports and serves them: the page and
// the API over HTTPS, the same over plain HTTP for a proxy it trusts, and the
// health and the metrics.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/cplieger/go/httpserver/v3"
)

// csp is the page policy: everything from forge-scout's own origin.
const csp = "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"

// hstsAge is the shortest the gates take.
const hstsAge = 365 * 24 * time.Hour

// Config is what the ports serve. Every field is required.
type Config struct {
	Certs   *httpserver.Certs
	Trusted *httpserver.TrustedProxies
	// API answers every path below /api/ and /.well-known/.
	API http.Handler
	// Pages answers every other one.
	Pages http.Handler
	// Credentials are the names the API takes a credential under.
	Credentials func() httpserver.CredentialNames
	// Errors writes the refusals of what stands in front of the API.
	Errors httpserver.ErrorResponder
	Record func(httpserver.RequestMetric)
	Logger *slog.Logger
	HTTPS  httpserver.ListenSetting
	Plain  httpserver.ListenSetting
	Ops    httpserver.OpsConfig
}

// Ports are the bound listeners.
type Ports struct {
	https, plain httpserver.Served
	ops          *httpserver.Ops
}

// Listen binds all three ports, or none.
func Listen(ctx context.Context, c *Config) (_ *Ports, err error) {
	https, err := httpserver.ListenTLS(ctx, c.HTTPS, c.Certs)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = https.Close()
		}
	}()
	plain, err := httpserver.Listen(ctx, c.Plain)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = plain.Close()
		}
	}()
	at, ok := https.Addr().(*net.TCPAddr)
	if !ok {
		return nil, errors.New("server: the HTTPS port has no number")
	}
	gate := httpserver.GateConfig{
		Certs: c.Certs, Trusted: c.Trusted, CredentialNames: c.Credentials, Errors: c.Errors, Logger: c.Logger,
		Security: []httpserver.SecurityOption{httpserver.WithCSP(csp), httpserver.WithReferrerPolicy("no-referrer")},
		HSTS:     httpserver.HSTS{MaxAge: hstsAge},
	}
	overHTTPS, err := httpserver.HTTPSGate(gate)
	if err != nil {
		return nil, err
	}
	overHTTP, err := httpserver.HTTPGate(gate, at.Port)
	if err != nil {
		return nil, err
	}
	ops, err := httpserver.ListenOps(ctx, c.Ops)
	if err != nil {
		return nil, err
	}
	served := func(gate httpserver.Middleware, l net.Listener) httpserver.Served {
		return httpserver.Served{Server: httpserver.New(c.handler(gate), httpserver.WithSlogErrorLog(slog.LevelWarn)), Listener: l}
	}
	return &Ports{https: served(overHTTPS, https), plain: served(overHTTP, plain), ops: ops}, nil
}

func (c *Config) handler(gate httpserver.Middleware) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", c.API)
	mux.Handle("/.well-known/", c.API)
	mux.Handle("/", c.Pages)
	return httpserver.Chain(mux,
		httpserver.Logging(httpserver.WithLogger(c.Logger), httpserver.WithRecordRouteMetric(c.Record)),
		httpserver.Recoverer(httpserver.WithRecoverLogger(c.Logger), httpserver.WithRecoverResponder(c.Errors)),
		gate,
		httpserver.NoStore(),
		httpserver.Gzip(),
	)
}

// Addrs are the addresses the ports are bound to.
func (p *Ports) Addrs() (https, plain, ops string) {
	return p.https.Listener.Addr().String(), p.plain.Listener.Addr().String(), p.ops.Addr().String()
}

// Run serves until ctx ends, and gives the requests under way time to end. It
// calls drain first, once.
func (p *Ports) Run(ctx context.Context, drain func(ctx context.Context)) error {
	p.https.Options = []httpserver.RunOption{httpserver.WithPreDrain(drain)}
	return httpserver.RunWithOps(ctx, p.ops, p.https, p.plain)
}
