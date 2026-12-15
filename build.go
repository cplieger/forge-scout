package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"

	"github.com/cplieger/forge-scout/internal/admin"
	"github.com/cplieger/forge-scout/internal/obs"
	"github.com/cplieger/forge-scout/internal/server"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/go/envx"
	"github.com/cplieger/go/filesafe"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
)

// serve runs the daemon until ctx is done: 0 after a clean stop, 1 when
// the start or a listener fails. A data file that does not open, its lock
// aside, is no start failure: both listeners serve and /healthz names it.
func serve(ctx context.Context, p *proc) int {
	logger := p.logger
	e, err := readEnv(p.getenv)
	if err != nil {
		startFailed(logger, &startRefusal{stage: stageConfig, setting: envDataDir, err: err})
		return 1
	}
	p.level.Set(e.level)
	if e.levelUnknown {
		logger.Warn("LOG_LEVEL names no level, logging at info", "valid", "debug, info, warn, error")
	}
	if err = httpserver.CheckListenAddrs(
		httpserver.ListenSetting{Name: string(envPlain), Addr: e.plain},
		httpserver.ListenSetting{Name: string(envOps), Addr: e.ops},
	); err != nil {
		startFailed(logger, &startRefusal{stage: stageListenCheck, err: err})
		return 1
	}
	policy, dropped := server.HostPolicy(string(envHosts), e.hosts, logger)
	if len(dropped.Setting) > 0 {
		logger.Warn("app.setting.refused", "setting", string(envHosts), "positions", oneBased(dropped.Setting))
	}
	schema, err := store.NewSchema()
	if err != nil {
		startFailed(logger, &startRefusal{stage: stageConfig, err: err})
		return 1
	}
	st, err := store.Open(e.dataDir, schema, logger)
	if err != nil {
		startFailed(logger, &startRefusal{stage: stageStoreLock, setting: envDataDir, file: "product", err: err})
		return 1
	}
	closeStore := sync.OnceFunc(func() {
		if cerr := st.Close(); cerr != nil {
			logger.Error("data file close failed", "file", st.Path(), "error", cerr)
		}
	})
	defer closeStore()
	a, refused := assemble(ctx, &inputs{env: &e, store: st, policy: policy, logger: logger})
	if refused != nil {
		startFailed(logger, refused)
		return 1
	}
	a.status.Set(true)
	class, failed := st.Failure()
	state := "open"
	if failed {
		state = class
	}
	logger.Info("forge-scout started", "version", version,
		"plain", a.product.Addr().String(), "ops", a.ops.Addr().String(),
		"file", st.Path(), "store", state)
	// The store closes after both servers drain, and before RunWithOps
	// stops the ops listener, so /healthz answers through the drain.
	left := atomic.Int32{}
	left.Store(2)
	done := func(context.Context) {
		if left.Add(-1) == 0 {
			closeStore()
		}
	}
	err = httpserver.RunWithOps(ctx, a.ops,
		httpserver.Served{Server: a.productSrv, Listener: a.product, Options: []httpserver.RunOption{
			httpserver.WithPreDrain(func(context.Context) { a.status.BeginDrain() }),
			httpserver.WithTeardown(done), httpserver.WithServeExit(done),
		}},
		httpserver.Served{Server: a.adminSrv, Listener: a.admin, Options: []httpserver.RunOption{
			httpserver.WithTeardown(done), httpserver.WithServeExit(done),
		}},
	)
	if err != nil {
		logger.Error("forge-scout stopped on a listener failure", "error", err)
		return 1
	}
	return 0
}

// oneBased counts positions from 1, as an operator counts a list's entries.
func oneBased(at []int) []int {
	out := make([]int, len(at))
	for i, p := range at {
		out[i] = p + 1
	}
	return out
}

// startRefusal is a refused start: the step that stopped it, the variable
// at fault where one is, and the store file for a store refusal.
type startRefusal struct {
	err     error
	stage   string
	setting envx.Key
	file    string
}

// The stage values of app.server.start_failed.
const (
	stageConfig      = "config"
	stageListenCheck = "listen_check"
	stageStoreLock   = "store_lock"
	stageAdminSocket = "admin_socket"
	stageListen      = "listen"
	stageOpsListen   = "ops_listen"
)

// startFailed logs a refused start as its one app.server.start_failed
// event. A directory or file open to group or other has its own code.
func startFailed(logger *slog.Logger, se *startRefusal) {
	attrs := []any{"stage", se.stage}
	if errors.Is(se.err, filesafe.ErrModeTooOpen) {
		attrs = append(attrs, "code", "mode_too_open")
	}
	if se.setting != "" {
		attrs = append(attrs, "setting", string(se.setting))
	}
	if se.file != "" {
		attrs = append(attrs, "file", se.file)
	}
	attrs = append(attrs, "error_type", errorType(se.err), "error", se.err)
	logger.Error("app.server.start_failed", attrs...)
}

// errorType is the Go type of err's innermost error, which a wrapping
// fmt.Errorf would otherwise hide.
func errorType(err error) string {
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			return fmt.Sprintf("%T", err)
		}
		err = inner
	}
}

// inputs is what assemble wires: the environment, the open store and the
// host check both listeners apply.
type inputs struct {
	env    *env
	store  *store.Store
	policy *httpserver.HostPolicy
	logger *slog.Logger
}

// assembly is every bound listener and its server, in the start order.
type assembly struct {
	status     *health.Status
	admin      net.Listener
	adminSrv   *http.Server
	product    net.Listener
	productSrv *http.Server
	ops        *httpserver.Ops
}

// assemble builds the series, the health checks and the servers, and
// binds the admin socket, then the product listener, then the ops
// listener. On a refusal it closes every listener it bound.
func assemble(ctx context.Context, in *inputs) (*assembly, *startRefusal) {
	st, logger := in.store, in.logger
	storeFailed := func() bool { _, failed := st.Failure(); return failed }
	o, err := obs.New(obs.Deps{StoreOpenFailed: storeFailed, Version: version})
	if err != nil {
		return nil, &startRefusal{stage: stageConfig, err: err}
	}
	a := &assembly{status: health.NewStatus(health.WithLogger(logger)), adminSrv: admin.Server(logger)}
	handler, err := server.Handler(&server.Config{UI: httpserver.NotFound(nil), Hosts: in.policy, Record: o.RecordHTTP, Logger: logger})
	if err != nil {
		return nil, &startRefusal{stage: stageConfig, err: err}
	}
	a.productSrv = httpserver.New(handler, httpserver.WithSlogErrorLog(slog.LevelWarn))
	if a.admin, err = admin.Listen(in.env.adminSocket, logger); err != nil {
		return nil, &startRefusal{stage: stageAdminSocket, setting: envAdminSocket, err: err}
	}
	if a.product, err = httpserver.Listen(ctx, httpserver.ListenSetting{Name: string(envPlain), Addr: in.env.plain}); err != nil {
		_ = a.admin.Close()
		return nil, &startRefusal{stage: stageListen, setting: envPlain, err: err}
	}
	checks := healthChecks(a.status, st)
	a.ops, err = httpserver.ListenOps(ctx, httpserver.OpsConfig{
		Metrics:    o.Handler(),
		Healthz:    health.CheckHandler(checks...),
		Readyz:     health.CheckHandler(checks...),
		HostPolicy: func() *httpserver.HostPolicy { return in.policy },
		Logger:     logger,
		Setting:    string(envOps),
		Addr:       in.env.ops,
	})
	if err != nil {
		_ = a.product.Close()
		_ = a.admin.Close()
		return nil, &startRefusal{stage: stageOpsListen, setting: envOps, err: err}
	}
	return a, nil
}

// healthChecks are the checks /healthz and /readyz both answer. A reason
// carries at most a class word, never error text: both answer without
// sign-in.
func healthChecks(status *health.Status, st *store.Store) []health.Check {
	// The class is the start's, exact while nothing swaps the file: a
	// Swap that can change it must rebuild this reason.
	opened := "the data file " + store.FileName + " cannot be opened"
	if class, failed := st.Failure(); failed {
		opened += ": " + class
	}
	return []health.Check{
		{Signal: status, Reason: "forge-scout is starting or shutting down"},
		{Signal: health.SignalFunc(func() bool { _, failed := st.Failure(); return !failed }), Reason: opened},
	}
}
