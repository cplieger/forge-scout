package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/access/account"
	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/act"
	"github.com/cplieger/forge-scout/internal/connections"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/modules/findings"
	"github.com/cplieger/forge-scout/internal/modules/workflows"
	"github.com/cplieger/forge-scout/internal/obs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/server"
	"github.com/cplieger/forge-scout/internal/settings"
	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forge-scout/internal/view"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
)

// The bounds of what waits for something outside.
const (
	keysWait  = 5 * time.Second
	closeWait = 5 * time.Second
)

// tlsName is the name in every serving certificate that a proxy on another
// machine asks for.
const tlsName = "forge-scout.internal"

// serve runs forge-scout until ctx is done: 0 after a clean stop, 1 when the
// start or a listener fails. A file that does not open is no failed start: the
// ports answer, and say which.
func serve(ctx context.Context, p *proc) int {
	a, err := open(ctx, p)
	if err != nil {
		p.logger.Error("app.server.start_failed", "error", err)
		return 1
	}
	a.status.Set(true)
	https, plain, ops := a.ports.Addrs()
	p.logger.Info("forge-scout started", "version", version, "https", https, "plain", plain, "ops", ops)
	err = a.run(ctx)
	if err != nil {
		p.logger.Error("app.server.stopped", "error", err)
		return 1
	}
	return 0
}

// errLost ends forge-scout. The store takes no more after such a save, and is whole
// when it opens again, which the next start does.
var errLost = errors.New("nobody knows how a save ended, so forge-scout ends and has to start again")

// app is everything that runs.
type app struct {
	files  *store.Files
	status *health.Status
	ports  *server.Ports
	// rounds is nil where a file of the store does not open.
	rounds *poll.Rounds
	// sites are the connections, or nil where a file of the store does not open.
	sites *connections.Service
	watch *status.Watch
	// people are the accounts, or nil where their file does not open.
	people  *account.Service
	closers []func(context.Context) error
}

// run serves until ctx ends or a file of the store has stopped, and closes everything.
func (a *app) run(ctx context.Context) error {
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	for _, db := range []*sqlitestore.DB{a.files.Accounts, a.files.Own} {
		if db == nil {
			continue
		}
		go func() {
			select {
			case <-db.Stopped():
				end(errLost)
			case <-ctx.Done():
			}
		}()
	}
	err := errors.Join(a.ports.Run(ctx, a.status.BeginDrain), a.close(ctx))
	if errors.Is(context.Cause(ctx), errLost) {
		return errors.Join(errLost, err)
	}
	return err
}

// close ends everything in the opposite order of its start.
func (a *app) close(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeWait)
	defer cancel()
	var errs []error
	for _, c := range slices.Backward(a.closers) {
		errs = append(errs, c(ctx))
	}
	return errors.Join(errs...)
}

func (a *app) later(c func(context.Context) error) { a.closers = append(a.closers, c) }

// open builds everything and binds the ports, or leaves nothing running.
func open(ctx context.Context, p *proc) (_ *app, err error) {
	e, err := readEnv(p.lookup)
	if err != nil {
		return nil, err
	}
	a := &app{status: health.NewStatus(health.WithLogger(p.logger))}
	defer func() {
		if err != nil {
			err = errors.Join(err, a.close(ctx))
		}
	}()
	chosen, err := settings.New()
	if err != nil {
		return nil, err
	}
	files, err := store.Open(ctx, e.dataDir, version, p.logger, chosen.Part())
	if err != nil {
		return nil, err
	}
	a.files = files
	a.later(files.Close)
	keys, err := openKeys(ctx, e.keyPath, files.New, p.logger)
	if err != nil {
		return nil, err
	}
	a.later(func(context.Context) error { return keys.Close() })
	c := &server.Config{
		HTTPS: e.https, Plain: e.plain, Logger: p.logger, Errors: httpwire.ListenerResponder(wirespec.Catalog),
		Credentials: func() httpserver.CredentialNames { return httpserver.CredentialNames{Cookies: accounts.CookieNames()} },
	}
	err = a.transport(ctx, c, e)
	if err != nil {
		return nil, err
	}
	a.watch = &status.Watch{Read: func(ctx context.Context) (*status.Facts, error) { return a.facts(ctx, c.Certs) }}
	metrics := obs.New(version, &obs.Source{Conditions: a.watch.All, Readings: a.readings})
	c.Record = metrics.RecordHTTP
	checks := []health.Check{{Signal: a.status, Reason: "forge-scout is starting or shutting down"}}
	for _, b := range files.Broken() {
		p.logger.Error("store.file.open_failed", "file", b.File, "error", b.Err)
		checks = append(checks, health.Check{Reason: b.File + ".db does not open"})
	}
	if files.Accounts == nil {
		c.API = refuse(c.Errors, httpwire.CodeAccountsUnavailable)
	} else if c.API, err = a.api(ctx, c, files, keys.Sealer(), chosen, p.level, e); err != nil {
		return nil, err
	}
	a.admin(ctx, e.dataDir, p.logger)
	if a.rounds != nil {
		checks = append(checks, health.Check{Signal: health.SignalFunc(func() bool { return !a.rounds.Stuck() }), Reason: "a reading does not end"})
	}
	c.Ops = httpserver.OpsConfig{
		Metrics: metrics.Handler(), Healthz: health.CheckHandler(checks...), Readyz: health.CheckHandler(checks...),
		Errors: c.Errors, Logger: p.logger, Setting: e.ops.Name, Addr: e.ops.Addr, HostsSetting: envHosts.String(), Hosts: e.hosts,
	}
	if a.ports, err = server.Listen(ctx, c); err != nil {
		return nil, err
	}
	return a, nil
}

// openKeys opens the key file, and makes one where none is. Where the store is
// older than that, somebody has lost the key: every token and every authenticator
// app has to be given again, unless they put the old file back.
func openKeys(ctx context.Context, path string, first bool, logger *slog.Logger) (*sealed.KeyFile, error) {
	ctx, cancel := context.WithTimeout(ctx, keysWait)
	defer cancel()
	keys, err := sealed.OpenKeyFile(ctx, path, sealed.WithLogger(logger))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", envKeyPath, err)
	}
	if keys.Sealer().KeyIDs().Current != "" {
		return keys, nil
	}
	if !first {
		logger.Error("store.key.lost", "setting", envKeyPath.String(),
			"hint", "the key file is gone and a new one is made: stop forge-scout and put the old one back, or connect every site and every authenticator app again")
	}
	if err := keys.Create(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("%s: %w", envKeyPath, err), keys.Close())
	}
	return keys, nil
}

// transport opens the certificates and the list of trusted proxies.
func (a *app) transport(ctx context.Context, c *server.Config, e *env) (err error) {
	names := make([]string, len(e.hosts))
	for i, h := range e.hosts {
		if h != "" {
			names[i] = "https://" + h
		}
	}
	authorities, _ := httpserver.NewAuthorities(nil, names) // the health port names an entry nothing can match
	c.Certs, err = httpserver.OpenCerts(ctx, httpserver.CertConfig{
		Dir: filepath.Join(e.dataDir, "tls"), TrustBundleFile: filepath.Join(e.dataDir, "tls-public", "bundle.pem"), FixedName: tlsName, Logger: c.Logger,
	}, authorities)
	if err != nil {
		return err
	}
	a.later(func(context.Context) error { return c.Certs.Close() })
	c.Trusted, _ = httpserver.NewTrustedProxies(ctx, nil, c.Logger)
	a.later(func(context.Context) error { return c.Trusted.Close() })
	return nil
}

// api builds the accounts and the API over the open files, and tells the ports
// what it takes for a credential.
func (a *app) api(ctx context.Context, c *server.Config, files *store.Files, keys *sealed.Sealer, chosen *settings.Settings, level *slog.LevelVar, e *env) (http.Handler, error) {
	accts, err := accounts.New(ctx, &accounts.Config{
		DB: files.Accounts, Keys: keys, Logger: c.Logger,
		Copy: func(context.Context) bool { return store.HasBackup(e.dataDir) },
	})
	if err != nil {
		return nil, err
	}
	a.later(accts.Close)
	a.people = accts.Account()
	guard, err := accesswire.New(accesswire.Config{Accounts: accts.Account(), Audit: accts.Audit, Logger: c.Logger})
	if err != nil {
		return nil, err
	}
	rate, err := httpserver.NewKeyedRateLimiter(httpserver.KeyedRate{})
	if err != nil {
		return nil, err
	}
	auth, err := guard.Routes(accesswire.RoutesConfig{Catalog: wirespec.Catalog, KeyRate: rate, Prefix: wirespec.Prefix})
	if err != nil {
		return nil, err
	}
	var calls []*httpwire.Adapter
	if files.Own != nil {
		if calls, err = a.reading(ctx, c, keep.New(files.Own), keys, chosen, level, guard); err != nil {
			return nil, err
		}
	}
	api, err := httpwire.New(wirespec.Table(auth, calls...), nil,
		httpwire.WithGuard(guard), httpwire.WithSchema(wirespec.Document), httpwire.WithReference(wirespec.Reference),
		httpwire.WithSealer(keys), httpwire.WithKeyRate(rate), httpwire.WithAppVersion(version), httpwire.WithLogger(c.Logger),
		httpwire.WithCursorOwner(func(p httpwire.Principal) string { return cmp.Or(p.Hint(), p.Credential()) }))
	if err != nil {
		return nil, err
	}
	names := api.Table().CredentialNames()
	names.Cookies = append(names.Cookies, accounts.CookieNames()...)
	c.Credentials = func() httpserver.CredentialNames { return names }
	if files.Own != nil {
		return api, nil
	}
	// People sign in while the app's own file does not open.
	mux := http.NewServeMux()
	mux.Handle(wirespec.Prefix+"/auth/", api)
	mux.Handle("/", refuse(c.Errors, httpwire.CodeStoreUnavailable))
	return mux, nil
}

// reading connects the sites and begins to read them. It answers its calls.
func (a *app) reading(ctx context.Context, c *server.Config, own *keep.Store, keys *sealed.Sealer, chosen *settings.Settings, level *slog.LevelVar, guard *accesswire.Guard) ([]*httpwire.Adapter, error) {
	gate := &half.Gate{}
	conns, err := connections.New(&connections.Config{
		Store: own, Keys: keys, Logger: c.Logger,
		Options: []forgeapi.Option{forgeapi.WithMutations(false), forgeapi.WithAttemptHook(gate.Hook())},
	})
	if err != nil {
		return nil, err
	}
	a.later(conns.Close)
	a.sites = conns
	var lists *view.View
	a.rounds = poll.NewRounds(&poll.Config{
		Store: own, Open: conns.Open, Modules: modules, Gate: gate, Logger: c.Logger, Choices: func() poll.Choices { return choicesOf(chosen.Now()) },
		Read: func(ctx context.Context, site int64) {
			if failed := lists.Count(ctx, site); failed != nil && ctx.Err() == nil {
				c.Logger.Warn("view.count.failed", "site", site, "error", failed)
			}
		},
	})
	lists = &view.View{
		Store: own, Caller: caller, Version: version, Offers: a.rounds.Offers, Trouble: func(id int64) string { st, _ := a.rounds.Standing(id); return st.Trouble }, Wrong: a.watch.Now,
		LeavesOut: func(it *forge.Item) bool { return chosen.Now().Item(it) }, Unread: func(r *forge.Repo) bool { return chosen.Now().Repository(r) },
	}
	err = chosen.Open(ctx, own.DB(), c.Logger, func(v *settings.Values, counts bool) {
		level.Set(v.Slog())
		if counts {
			a.rounds.Rejudge(context.WithoutCancel(ctx))
			a.rounds.Refresh(0)
		}
	})
	if err != nil {
		return nil, err
	}
	a.later(chosen.Close)
	a.runs(ctx, "a reading", a.rounds.Run)
	calls, err := conns.Calls(a.rounds.Standing)
	if err != nil {
		return nil, err
	}
	choices, err := chosen.Calls(func(ctx context.Context) string { _, name := caller(ctx); return name })
	if err != nil {
		return nil, err
	}
	acts := act.New(ctx, &act.Service{
		Store: own, Open: conns.OpenActing, OpenReading: conns.Open, Rounds: a.rounds, Logger: c.Logger, Who: func(ctx context.Context) string { _, name := caller(ctx); return name },
		May: func(ctx context.Context, right string) (bool, error) {
			may, err := guard.MayRead(ctx, httpwire.PrincipalOf(ctx), []httpwire.Access{wire.Right(right)})
			return err == nil && may[0], err
		},
	})
	a.runs(ctx, "a merge", acts.Run)
	a.runs(ctx, "a batch", acts.RunBatches)
	return append(calls, a.rounds.Calls(), lists.Calls(), choices, acts.Calls()), nil
}

// runs has run go on until forge-scout is told to stop. The app closes once it has
// ended.
func (a *app) runs(ctx context.Context, what string, run func(ctx context.Context) error) {
	ctx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	a.later(func(ctx context.Context) error {
		stop()
		select {
		case ended := <-done:
			return ended
		case <-ctx.Done():
			return errors.New(what + " did not end in time")
		}
	})
}

// facts are what a condition can come from. A file that cannot be read is one of them.
func (a *app) facts(ctx context.Context, certs *httpserver.Certs) (*status.Facts, error) {
	f := &status.Facts{Files: map[string]sqlitestore.State{}, Certs: new(certs.Facts())}
	for _, b := range a.files.Broken() {
		f.Closed = append(f.Closed, b.File)
	}
	for name, db := range map[string]*sqlitestore.DB{store.Accounts: a.files.Accounts, store.Own: a.files.Own} {
		if db == nil {
			continue
		}
		state, err := db.State(ctx)
		if err != nil {
			f.Unread(name)
			continue
		}
		f.Files[name] = state
	}
	if a.sites != nil {
		all, err := a.sites.Docs(ctx)
		if err != nil {
			f.Unread(store.Own)
		}
		f.Connections = all
	}
	return f, ctx.Err()
}

// readings are when each connection was read, and by when it is read again.
func (a *app) readings() []poll.Reading {
	if a.rounds == nil {
		return nil
	}
	return a.rounds.Readings()
}

// choicesOf is what of the settings v concerns the reading.
func choicesOf(v *settings.Values) poll.Choices {
	return poll.Choices{Unread: v.Repository, Robot: v.Robot, Every: v.Every(), IdleAfter: v.IdleAfter(), ForksFindings: v.Reading.ForksFindings}
}

// caller is the person behind a request, or whose key it carries.
func caller(ctx context.Context) (id int64, name string) {
	p, ok := accesswire.Principal(ctx)
	if !ok || p.User == nil {
		return 0, ""
	}
	return p.User.ID, p.User.Username
}

// modules are what a client's site has beside items and runs.
func modules(c *forgeapi.Client) (poll.WorkflowSource, poll.FindingSource) {
	if workflows.Offered(c) {
		return workflows.Source{}, findings.Source{}
	}
	return nil, findings.Source{}
}

// refuse answers every request with code.
func refuse(errs httpserver.ErrorResponder, code errcode.Code) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		errs(w, r, http.StatusServiceUnavailable, code, "a file of forge-scout does not open")
	})
}
