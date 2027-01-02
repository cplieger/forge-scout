package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/access/accessadmin"
	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/access/accesswire/signin"
	"github.com/cplieger/access/account"
	"github.com/cplieger/forge-scout/docs"
	"github.com/cplieger/forge-scout/internal/accounts"
	"github.com/cplieger/forge-scout/internal/act"
	"github.com/cplieger/forge-scout/internal/backups"
	"github.com/cplieger/forge-scout/internal/connections"
	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/half"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/modules/findings"
	"github.com/cplieger/forge-scout/internal/modules/mergequeue"
	"github.com/cplieger/forge-scout/internal/modules/workflows"
	"github.com/cplieger/forge-scout/internal/obs"
	"github.com/cplieger/forge-scout/internal/poll"
	"github.com/cplieger/forge-scout/internal/settings"
	"github.com/cplieger/forge-scout/internal/status"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forge-scout/internal/view"
	"github.com/cplieger/forge-scout/internal/wire"
	"github.com/cplieger/forge-scout/internal/wirespec"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/lifecycle"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/measure/v3"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storecmd"
	"github.com/cplieger/go/storewire/backupapi"
	"github.com/cplieger/go/storewire/reachapi"
	"github.com/cplieger/go/storewire/settingsapi"
	"golang.org/x/sync/singleflight"
)

// The bounds of what waits for something outside. closeWait is for a start that failed: a stop
// has the time of lifecycle.
const (
	keysWait  = 5 * time.Second
	closeWait = 5 * time.Second
	// keyWait is how long a look at the key file may take.
	keyWait = 5 * time.Second
)

// serve runs forge-scout until ctx is done: 0 after a clean stop, 1 when the
// start or a listener fails. A file that does not open is no failed start: the
// ports answer, and say which.
func serve(ctx context.Context, p *proc) int {
	lifecycle.Begin(p.logger, program, version)
	a, err := open(ctx, p)
	if err != nil {
		p.logger.Error("app.start.failed", "error", err, "detail", storecmd.Explain(store.OnServer, err))
		return 1
	}
	a.status.Set(true)
	accessadmin.LogSetup(ctx, p.logger, a.people, "docker exec "+program+" /"+program, a.address(ctx))
	err = a.run(ctx)
	if errors.Is(err, errAgain) {
		p.logger.Info("app.restart.wanted", "ended", err)
		return 1 // so that a policy such as on-failure starts it again too
	}
	if err != nil {
		p.logger.Error("app.run.failed", "stage", lifecycle.Stage(err), "error", err)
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
	faults faults
	// backups are the calls over them, and acts what a restart would cut. again has
	// forge-scout end for a restart.
	backups *backupapi.Calls
	acts    *act.Service
	again   chan struct{}
	// own is the app's own file with its tables, or nil where one does not open.
	own    *keep.Store
	logger *slog.Logger
	// lines is the API, or nil where the accounts do not open.
	lines  *httpwire.API
	status *health.Status
	// ports are open before anything runs that asks them, and site is what they answer with.
	ports *httpserver.Ports
	site  *httpserver.Site
	// signIn are the settings of the sign-in, and reach those of the ports beside them. renamed
	// says that people call forge-scout by other names.
	signIn  *signin.Set
	reach   *reachapi.Section
	renamed chan struct{}
	// chosen are forge-scout's own settings.
	chosen *settings.Settings
	// rounds is nil where a file of the store does not open.
	rounds *poll.Rounds
	// gate counts what the readings take of what each site allows.
	gate half.Gate
	// sites are the connections, or nil where a file of the store does not open.
	sites *connections.Service
	// watch is what is wrong, and said what of it the log and /healthz know.
	watch *status.Watch
	said  *health.ConditionLog
	// people are the accounts, or nil where their file does not open.
	people *account.Service
	// key is what is wrong with the key file, with no code where it is right. keys is nil for one
	// that cannot be used.
	key  status.Key
	keys *sealed.KeyFile
	// keyPath is where the key file has to be, and looks are those that ask whether it still is.
	// lookedAt is when the one under way began.
	keyPath  string
	looks    singleflight.Group
	lookedAt atomic.Pointer[time.Time]
	// known are those who have an account, and write has an entry in their security log.
	known func(ctx context.Context) (map[int64]string, error)
	write func(ctx context.Context, asks, about string) error
	// parts run as long as forge-scout does, and closers are called once they have ended, the
	// last one first.
	parts   []lifecycle.Part
	closers []func(context.Context) error
}

// errAgain ends forge-scout so that whoever runs it starts it again: a person wants a
// backup back, which the next start sees to before it opens the store.
var errAgain = errors.New("forge-scout ends and has to start again to bring a backup back")

// restart begins to end forge-scout, and returns at once.
func (a *app) restart() {
	select {
	case a.again <- struct{}{}:
	default: // it does already
	}
}

// cuts says what a restart cuts now.
func (a *app) cuts(context.Context) (string, error) {
	if a.acts != nil && a.acts.Busy() {
		return "What you started for several things at once ends with the restart, and does not go on by itself.", nil
	}
	return "", nil
}

// run serves until ctx ends, a file of the store has stopped or a person wants a
// restart, and closes everything.
func (a *app) run(ctx context.Context) error {
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	a.runs("restart", func(ctx context.Context) error {
		select {
		case <-a.again:
			end(errAgain) // the error of a part would stand in the log as a failure
			<-ctx.Done()
		case <-ctx.Done():
		}
		return nil
	})
	for _, db := range a.stores() {
		a.runs("store", func(ctx context.Context) error {
			select {
			case <-db.Stopped():
				return errLost
			case <-ctx.Done():
				return nil
			}
		})
	}
	a.runs("ports", func(ctx context.Context) error { return a.ports.Run(ctx, a.site) })
	err := lifecycle.Run(ctx, lifecycle.Config{Logger: a.logger, Drain: a.status.BeginDrain, Parts: a.parts, Close: a.closers})
	if err == nil && errors.Is(context.Cause(ctx), errAgain) {
		return errAgain
	}
	return err
}

// drain ends what the ports would wait for: the pages that listen.
func (a *app) drain(ctx context.Context) {
	if a.lines == nil {
		return
	}
	if err := a.lines.Shutdown(ctx); err != nil {
		a.logger.Warn("app.lines.open", "error", err)
	}
}

// close ends what a start that failed has opened, in the opposite order.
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
	a := &app{status: health.NewStatus(health.WithLogger(p.logger)), logger: p.logger, again: make(chan struct{}, 1), renamed: make(chan struct{}, 1)}
	defer func() {
		if err != nil {
			err = errors.Join(err, a.close(ctx))
		}
	}()
	chosen, err := settings.New()
	if err != nil {
		return nil, err
	}
	// Where the data is gone, whoever comes first is perhaps not the owner.
	if a.signIn, a.reach, err = accounts.SignIn(&accounts.WayIn{Copied: a.remains, Renamed: a.rename, File: a.accounts, Logger: p.logger}); err != nil {
		return nil, err
	}
	sealer := &sealed.Sealer{} // which has no key
	a.chosen, a.keyPath = chosen, e.keyPath
	files, err := store.Open(ctx, &store.Config{
		Data: e.dataDir, Version: version, Logger: p.logger, Signs: []string{e.keyPath}, Settings: chosen.All(), SignIn: a.signIn.Settings(), Changed: func() { a.backups.Changed() },
		KeyID: func() string {
			return sealer.KeyIDs().Current
		},
		KeepAll: a.keepAll, KeyGone: a.keyGone,
	})
	if err != nil {
		return nil, err
	}
	a.files = files
	a.later(files.Close)
	a.keys, a.key, err = openKeys(ctx, e, files, p.logger)
	if err != nil {
		return nil, err
	}
	if a.keys != nil {
		a.later(func(context.Context) error { return a.keys.Close() })
	}
	if a.key.Code == "" {
		sealer = a.keys.Sealer()
	}
	a.backups, err = backups.Calls(&backups.Config{Files: files, Section: chosen.Backups(), Who: name, Restart: a.restart, Note: a.cuts, Write: a.note, Zone: chosen.Place, Logger: p.logger})
	if err != nil {
		return nil, err
	}
	a.watch = &status.Watch{Read: a.facts}
	metrics := obs.New(version, &obs.Source{Failed: p.failed, Conditions: a.watch.All, Readings: a.readings, Taken: a.gate.Taken, More: []*measure.Collector{sqlitestore.Metrics(files.Set), files.Backups.Metrics()}})
	policy, err := httpserver.SPAPolicy(nil)
	if err != nil {
		return nil, err
	}
	a.site = &httpserver.Site{
		Errors: httpwire.ListenerResponder(wirespec.Catalog), Drain: a.drain, PagePolicy: policy,
		CredentialNames: func() httpserver.CredentialNames { return httpserver.CredentialNames{Cookies: accounts.CookieNames()} },
		Log:             []httpserver.LogOption{httpserver.WithRecordRouteMetric(metrics.RecordHTTP), httpserver.WithPathValue("id", numbered), httpserver.WithTemplatePathsUnder(wirespec.Prefix + "/forges/devices/")},
		Inner:           []httpserver.Middleware{httpserver.NoStore(), httpserver.Gzip()},
	}
	if failed := a.serve(ctx, sealer, chosen, p.logAs); failed != nil {
		return nil, failed
	}
	if a.said, err = status.NewLog(p.logger); err != nil {
		return nil, err
	}
	checks := append([]health.Check{{Signal: a.status, Reason: "forge-scout is starting or shutting down"}}, a.missing()...)
	if a.rounds != nil {
		checks = append(checks, health.Check{Signal: health.SignalFunc(func() bool { return !a.rounds.Stuck() }), Reason: "a reading does not end"})
	}
	checks = append(append(checks, a.said.Checks()...), health.Check{Signal: health.SignalFunc(func() bool { return !a.watch.Hangs() }), Reason: "the look at what is wrong does not end"})
	a.ports, err = a.reach.OpenPorts(ctx, &httpserver.PortsConfig{
		Name: program, DataDir: e.dataDir, Logger: p.logger, Addrs: httpserver.PortAddrs{HTTPS: e.https.Addr, Plain: e.plain.Addr, Ops: e.ops.Addr},
		Metrics: metrics.Handler(), Healthz: health.CheckHandler(checks...), Readyz: health.CheckHandler(checks...),
	})
	if err != nil {
		return nil, err
	}
	a.watch.Tell(ctx, a.said) // so /healthz is right from the first moment
	a.keepBackups(ctx)
	a.admin(e, p.logger)
	a.runs("backups", a.nights)
	a.runs("files", a.check)
	a.runs("status", func(ctx context.Context) error { return a.watch.Follow(ctx, a.said, p.logger) })
	a.runs("names", a.follow)
	return a, nil
}

// numbered reports the id of a pull request, an issue, a run or a workflow, which the log may
// show: it is made of numbers, and no key is.
func numbered(id string) bool { return strings.Trim(id, "0123456789.") == "" }

// client is where a request comes from: the sign-in counts its wrong passwords by it.
func (a *app) client(r *http.Request) access.ClientAddr { return access.ClientAddr(a.ports.Visitor(r)) }

// rename has the ports go by other names soon. It can run inside a save, so it waits for nothing.
func (a *app) rename() {
	select {
	case a.renamed <- struct{}{}:
	default: // they will read these too
	}
}

// address is where people open forge-scout, in words while nobody has given it a name.
func (a *app) address(ctx context.Context) string {
	if db, err := a.accounts(); err == nil {
		if at, _, err := accounts.Names(ctx, db, a.signIn); err == nil && len(at) > 0 {
			return at[0]
		}
	}
	_, port, _ := net.SplitHostPort(a.ports.Addrs().HTTPS)
	return "https://<address of this machine>:" + port
}

// accounts is the open file of the accounts.
func (a *app) accounts() (*sqlitestore.DB, error) {
	if a.files == nil || a.files.Accounts == nil {
		return nil, errors.New("the accounts do not open")
	}
	return a.files.Accounts, nil
}

// follow has the ports go by names that no page waits for, those of the first setup and of the
// command on the server, until ctx ends.
func (a *app) follow(ctx context.Context) error {
	var again <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-a.renamed:
		case <-again:
		}
		again = nil
		if err := a.reach.Apply(ctx); err != nil && ctx.Err() == nil {
			a.logger.Error("app.names.unchanged", "error", err, "detail", "no certificate could be made for the new names, so forge-scout answers to those from before, and tries again in a minute")
			again = time.After(time.Minute)
		}
	}
}

// note writes into the security log what somebody asks for about a backup.
func (a *app) note(ctx context.Context, asks, about string) error { return a.write(ctx, asks, about) }

// missing are the reasons of the store for which forge-scout is not healthy.
func (a *app) missing() (checks []health.Check) {
	for _, b := range a.files.Broken() {
		a.logger.Error("store.file.open_failed", "file", b.File, "error", b.Err, "detail", storecmd.Explain(store.OnServer, b.Err))
		checks = append(checks, health.Check{Reason: b.File + ".db does not open"})
	}
	return checks
}

// keyTroubles are the words of the log for a key file that is not the right one.
var keyTroubles = map[status.ConditionCode]string{
	status.KeyFileMissing:  "the key file is missing and stored secrets need it: put it back and start forge-scout again. No new key is made by itself: if the file is lost for good, forge-scout admin new-key makes one.",
	status.KeyFileForeign:  "the key file is that of another installation, and no stored secret opens with it: put the right one in its place and start forge-scout again. If that one is lost for good, move this one away and start forge-scout, and it says what to do next.",
	status.KeyFileOlder:    "the key file is one from before, and what was stored since does not open with it: put the later one in its place and start forge-scout again. If that one is lost for good, forge-scout admin new-key goes on with this one.",
	status.KeyFileUnusable: "the key file is there and cannot be used, for the reason named here: put a good copy in its place, for the user that forge-scout runs as, and start forge-scout again. If there is no good copy, move the file away and start forge-scout, and it says what to do next.",
}

// openKeys opens the key file, and says what is wrong with it. Where none is, it makes one only
// while nothing is sealed: a new key would cost every token and every authenticator app, and the
// disk with the old one may only be late.
func openKeys(ctx context.Context, e *env, files *store.Files, logger *slog.Logger) (keys *sealed.KeyFile, wrong status.Key, err error) {
	wait, cancel := context.WithTimeout(ctx, keysWait)
	defer cancel()
	wrong.Path = e.keyPath
	keys, failed := sealed.OpenKeyFile(wait, e.keyPath, sealed.WithLogger(logger))
	kept, unread := files.Set().CheckKey(ctx, keys.Sealer()) // which names a file that does not open beside it: it may hold some
	switch is := keys.Sealer().KeyIDs().Current != ""; {
	case failed != nil:
		wrong.Code, wrong.Reason = status.KeyFileUnusable, sealed.UnusableReason(failed)
	case kept.Foreign:
		wrong.Code = status.KeyFileForeign
	case !kept.Newer.IsZero():
		wrong.Code, wrong.Later = status.KeyFileOlder, kept.Newer
	case is:
		return keys, status.Key{}, nil
	case unread != nil || kept.Sealed > 0:
		wrong.Code = status.KeyFileMissing
	default:
		if err = keys.Create(wait); err == nil {
			err = files.Set().NewKey(ctx, keys.Sealer()) // the store notes its name
		}
		if err != nil {
			return nil, status.Key{}, errors.Join(fmt.Errorf("%s: %w", envKeyPath, err), keys.Close())
		}
		return keys, status.Key{}, nil
	}
	logger.Error("store.key.wrong", "code", wrong.Code, "setting", envKeyPath.String(), "path", e.keyName(), "sealed", kept.Sealed, "reason", wrong.Reason, "error", errors.Join(failed, unread),
		"detail", keyTroubles[wrong.Code]+" Until then no site is read, and nobody can sign in with an authenticator app.")
	return keys, wrong, nil
}

// newKey makes a key file in the place of one that is lost for good, or goes on with one from
// before, and answers how many stored secrets no longer open. forge-scout goes by it from its
// next start. Where the store could not note the new key, a second call does.
func (a *app) newKey(ctx context.Context) (lost int, err error) {
	if a.keys == nil {
		return 0, accessadmin.ErrKeyThere
	}
	if a.keyGone() {
		return 0, errKeyGone
	}
	kept, err := a.files.Set().CheckKey(ctx, a.keys.Sealer())
	if err != nil {
		return 0, err
	}
	switch {
	case a.key.Code == status.KeyFileOlder:
		kept.Sealed = 0 // nobody knows how many of them were sealed since
	case a.key.Code == status.KeyFileMissing && a.keys.Sealer().KeyIDs().Current != "": // made by a call before
	default:
		if err := a.keys.Create(ctx); errors.Is(err, sealed.ErrKeyExists) {
			return 0, accessadmin.ErrKeyThere
		} else if err != nil {
			return 0, err
		}
	}
	return kept.Sealed, a.files.Set().NewKey(ctx, a.keys.Sealer())
}

// serve gives the site the API and the pages, or a refusal while something is missing that
// they need.
func (a *app) serve(ctx context.Context, keys *sealed.Sealer, chosen *settings.Settings, logAs func(*settings.Values)) (err error) {
	api := refuse(a.site.Errors, httpwire.CodeAccountsUnavailable, unopened)
	if a.files.Accounts != nil {
		if api, err = a.api(ctx, keys, chosen, logAs); err != nil {
			return err
		}
	}
	seen, err := pages(a.site.Errors, a.logger, a.files.Broken())
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle(wirespec.Prefix+"/", api)
	mux.Handle("/.well-known/", api)
	mux.Handle("/", seen)
	a.site.Handler = mux
	return nil
}

// api builds the accounts and the API over the open files, and tells the ports
// what it takes for a credential.
func (a *app) api(ctx context.Context, keys *sealed.Sealer, chosen *settings.Settings, logAs func(*settings.Values)) (http.Handler, error) {
	passing := keys // what is sealed for the page alone
	if a.key.Code != "" {
		passing = sealed.NewEphemeral()
	}
	accts, err := accounts.New(ctx, &accounts.Config{DB: a.files.Accounts, Keys: passing, Keyless: a.key.Code != "", SignIn: a.signIn, Client: a.client, Logger: a.logger})
	if err == nil {
		a.later(accts.Close)
		_, err = accts.People(ctx)
	}
	if err != nil { // the outage page and the commands of the store help then
		a.files.Unreadable(store.Accounts, err)
		return refuse(a.site.Errors, httpwire.CodeAccountsUnavailable, unopened), nil
	}
	a.people, a.known, a.write = accts.Account(), accts.People, accts.Note
	guard, err := accesswire.New(accesswire.Config{Accounts: accts.Account(), Logger: a.logger})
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
	var own []settingsapi.Set
	if a.files.Own != nil {
		a.own = keep.New(a.files.Own)
		var set settingsapi.Set
		switch calls, set, err = a.reading(ctx, keys, chosen, logAs, guard); {
		case errors.Is(err, errUnread):
			a.files.Unreadable(store.Own, err)
			a.own, a.sites, a.rounds, calls = nil, nil, nil, nil
		case err != nil:
			return nil, err
		default:
			own = append(own, set)
		}
	}
	if a.files.Own == nil {
		calls = append(calls, (&view.View{Caller: caller, Version: version, Wrong: a.watch.Now, Zone: chosen.Place}).Outage())
	}
	places, err := a.signIn.Adapter(a.people, own...)
	if err != nil {
		return nil, err
	}
	places.Watch = chosen.Watch
	api, err := httpwire.New(wirespec.Table(auth, append(calls, places, a.backups.Adapter())...), nil,
		httpwire.WithGuard(guard), httpwire.WithSchema(docs.OpenAPI), httpwire.WithReference(docs.Reference),
		httpwire.WithSealer(passing), httpwire.WithKeyRate(rate), httpwire.WithAppVersion(version), httpwire.WithLogger(a.logger),
		httpwire.WithCursorOwner(func(p httpwire.Principal) string { return cmp.Or(p.Hint(), p.Credential()) }))
	if err != nil {
		return nil, err
	}
	a.lines = api
	names := api.Table().CredentialNames()
	names.Cookies = append(names.Cookies, accounts.CookieNames()...)
	a.site.CredentialNames = func() httpserver.CredentialNames { return names }
	if a.files.Own != nil {
		return api, nil
	}
	// While the app's own file does not open, people sign in, see what is wrong and bring a
	// backup back.
	mux := http.NewServeMux()
	for _, area := range []string{"/auth/", "/signin/", "/status", "/status/", "/needs", "/backups", "/backups/"} {
		mux.Handle(wirespec.Prefix+area, api)
	}
	mux.Handle("/", refuse(a.site.Errors, httpwire.CodeStoreUnavailable, unopened))
	return mux, nil
}

// errUnread is of the app's own file, which opened.
var errUnread = errors.New("the file cannot be read")

// reading connects the sites and begins to read them. It answers its calls, and its settings.
func (a *app) reading(ctx context.Context, keys *sealed.Sealer, chosen *settings.Settings, logAs func(*settings.Values), guard *accesswire.Guard) (calls []*httpwire.Adapter, set settingsapi.Set, err error) {
	own := a.own
	if failed := a.settle(ctx); failed != nil {
		return nil, set, fmt.Errorf("%w: %w", errUnread, failed)
	}
	conns, err := connections.New(&connections.Config{
		Store: own, Keys: keys, Logger: a.logger, People: a.known, KeyGone: a.keyGone,
		Options: func(connection string) []forgeapi.Option {
			return []forgeapi.Option{forgeapi.WithMutations(false), forgeapi.WithAttemptHook(a.gate.Hook(connection))}
		},
	})
	if err != nil {
		return nil, set, err
	}
	a.later(conns.Close)
	a.sites = conns
	waits, err := view.NewNeeds(a.files.Set, a.watch.Now, caller)
	if err != nil {
		return nil, set, err
	}
	a.watch.OnChange(func() { waits.Changed() })
	var lists *view.View
	a.rounds = poll.NewRounds(&poll.Config{
		Store: own, Open: conns.Open, Modules: modules, Gate: &a.gate, Logger: a.logger, Choices: func() poll.Choices { return choicesOf(chosen.Now()) },
		Read: func(ctx context.Context, site int64) {
			if failed := lists.Count(ctx, site); failed != nil && ctx.Err() == nil {
				a.logger.Warn("view.count.failed", "site", site, "error", failed)
			}
		},
	})
	lists = &view.View{
		Store: own, Caller: caller, Version: version, Offers: a.rounds.Offers, Trouble: func(id int64) string { st, _ := a.rounds.Standing(id); return st.Trouble }, Needs: waits,
		Zone:      func() *time.Location { return chosen.Now().Zone },
		Acts:      func(ctx context.Context, kind string, id view.ID) view.Stand { return a.acts.Acts(ctx, kind, id) },
		LeavesOut: func(site string, it *forge.Item) int { return chosen.Now().Item(site, it) }, Unread: func(site string, r *forge.Repo) bool { return chosen.Now().Repository(site, r) },
	}
	calls, err = conns.Calls(a.rounds.Standing, func(ctx context.Context, site int64) error {
		return errors.Join(a.rounds.Judge(ctx, site), lists.Count(ctx, site))
	})
	if err != nil {
		return nil, set, err
	}
	may := func(ctx context.Context, right string) (bool, error) {
		has, failed := guard.MayRead(ctx, httpwire.PrincipalOf(ctx), []httpwire.Access{wire.Right(right)})
		return failed == nil && has[0], failed
	}
	set = chosen.Set(name, func(ctx context.Context, right string) bool { has, _ := may(ctx, right); return has }, a.backups, func(ctx context.Context) error {
		a.rounds.Rejudge(ctx) // a file can have taken an owner off
		return a.backups.Apply(ctx)
	}, conns.Table())
	if err := a.begin(ctx, own, chosen, logAs, func() { waits.Changed() }); err != nil {
		return nil, set, fmt.Errorf("%w: %w", errUnread, err)
	}
	a.runs("reading", a.rounds.Run)
	acts := act.New(ctx, &act.Service{
		Store: own, Open: conns.OpenActing, OpenReading: conns.Open, Rounds: a.rounds, Logger: a.logger, Caller: caller,
		May: may, Ready: conns.Ready,
	})
	// What the ports and a batch have sent is written down before the store closes.
	a.parts = append(a.parts, lifecycle.Part{Name: "actions", Run: acts.Run, Last: true})
	a.runs("batches", acts.RunBatches)
	a.acts = acts
	return append(calls, a.rounds.Calls(), lists.Calls(), waits.Adapter(), acts.Calls()), set, nil
}

// begin puts the settings in force. Over data that was there before, those that delete wait until
// somebody has said that they are right. moved is called when what waits can be something else.
func (a *app) begin(ctx context.Context, own *keep.Store, chosen *settings.Settings, logAs func(*settings.Values), moved func()) error {
	if err := chosen.Begin(ctx, own.DB(), !a.files.New); err != nil {
		return err
	}
	err := chosen.Open(ctx, own.DB(), a.logger, func(v *settings.Values, counts bool) {
		logAs(v)
		if v.Unread {
			a.logger.Warn("settings.history.unreadable", "detail", "the length of the history is stored in a form that this version does not take, so no day of it is deleted: save it again in the settings")
		}
		own.KeepHistory(v.HistoryFor())
		own.KeepActions(v.ActionsFor())
		if failed := own.Limit(context.WithoutCancel(ctx), v.MaxBytes()); failed != nil {
			a.logger.Error("store.limit.unset", "error", failed)
		}
		if counts {
			a.rounds.Rejudge(context.WithoutCancel(ctx))
			a.rounds.Refresh(0)
			moved()
		}
	})
	if err != nil {
		return err
	}
	a.later(chosen.Close)
	return nil
}

// runs has run go on until forge-scout is told to stop. name stands in the last line of the log
// where it is what ended forge-scout.
func (a *app) runs(name string, run func(ctx context.Context) error) {
	a.parts = append(a.parts, lifecycle.Part{Name: name, Run: run})
}

// facts are what a condition can come from. A file that cannot be read is one of them.
func (a *app) facts(ctx context.Context) (*status.Facts, error) {
	key := a.key
	if a.keyGone() {
		key = status.Key{Code: status.KeyFileGone, Path: a.keyPath}
	}
	f := &status.Facts{Key: key, Files: map[string]sqlitestore.State{}, Ports: a.ports.Conditions(), Readings: a.readings(), Backups: a.files.Backups.State(time.Now()).Conditions}
	for _, b := range a.files.Broken() {
		f.Unread(b.File, b.Err)
	}
	unread := a.read(ctx, f)
	switch {
	case a.sites == nil:
	case unread[store.Accounts] != nil: // which say whose the connections are
		f.Unasked = append(f.Unasked, status.OfConnections()...)
	default:
		err := a.settle(ctx)
		if err != nil {
			unread[store.Own] = errors.Join(unread[store.Own], err)
		}
		all, err := a.sites.Docs(ctx)
		f.Connections, unread[store.Own] = all, errors.Join(unread[store.Own], err)
		if err != nil {
			f.Unasked = append(f.Unasked, status.OfConnections()...)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for name, err := range unread {
		a.faults.tell(a.logger, name, "read", err)
		if why := a.faults.at(name); why != nil {
			f.Unread(name, why)
		}
	}
	return f, nil
}

// read has f know how each open file stands, and answers why one could not be asked.
func (a *app) read(ctx context.Context, f *status.Facts) map[string]error {
	unread := map[string]error{}
	for name, db := range a.stores() {
		look := db.State
		if name == store.Own && a.own != nil {
			look = a.own.State // which knows the limit a person chose
		}
		is, err := look(ctx)
		f.Files[name], unread[name] = is, errors.Join(err, is.Why)
	}
	if a.own != nil {
		var err error
		f.Settings, err = a.chosen.Conditions(ctx, a.own.DB())
		if err != nil {
			f.Unasked = append(f.Unasked, settings.Codes().Names()...)
		}
		unread[store.Own] = errors.Join(unread[store.Own], err)
	}
	if a.people != nil {
		invalid, err := a.signIn.Conditions(ctx)
		f.Settings = append(f.Settings, invalid...)
		if err != nil {
			f.Unasked = append(f.Unasked, settings.Invalid)
		}
		_, unknown := a.known(ctx) // whose the connections are
		unread[store.Accounts] = errors.Join(unread[store.Accounts], err, unknown)
	}
	return unread
}

// settle takes the accounts at the sites from those who are not here any more. It asks
// to whom something belongs before it asks who is here, so nobody who comes in between is
// gone, and nobody is where the accounts cannot be read.
func (a *app) settle(ctx context.Context) error {
	all, err := a.own.People(ctx)
	if err != nil {
		return err
	}
	names, err := a.known(ctx)
	if err != nil {
		return err
	}
	gone := slices.DeleteFunc(all, func(person int64) bool { return names[person] != "" })
	if err = a.own.Settle(ctx, gone); err == nil && len(gone) > 0 {
		a.logger.Info("connection.person.gone", "people", len(gone))
	}
	return err
}

// stores are the open files by their names.
func (a *app) stores() map[string]*sqlitestore.DB {
	all := map[string]*sqlitestore.DB{store.Accounts: a.files.Accounts, store.Own: a.files.Own}
	maps.DeleteFunc(all, func(_ string, db *sqlitestore.DB) bool { return db == nil })
	return all
}

// faults are the files that cannot be read, by what found that out.
type faults struct {
	of map[[2]string]error
	mu sync.Mutex
}

// tell keeps that a look at file ended with err, which stands in the log once.
func (f *faults) tell(logger *slog.Logger, file, look string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at := [2]string{file, look}
	if err != nil && f.of[at] == nil {
		logger.Error("store.file.unread", "file", file, "look", look, "error", err)
	}
	if f.of == nil {
		f.of = map[[2]string]error{}
	}
	f.of[at] = err
}

// at is why a look found file at fault, nil where none did.
func (f *faults) at(file string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, err := range f.of {
		if err != nil && k[0] == file {
			return err
		}
	}
	return nil
}

// keepAll reports that no backup may be removed: whoever could take a wrong number back has to
// be able to sign in.
func (a *app) keepAll() bool {
	return a.people == nil || a.key.Code != "" || a.faults.at(store.Accounts) != nil
}

// keyGone reports that the key file is not in its place any more, or is another one. Only the
// running forge-scout has the key then, and a new start would lose it with everything it has
// sealed. A folder that does not answer counts as gone, and until it does nobody waits again:
// each look joins the first, and waits for what is left of its time.
func (a *app) keyGone() bool {
	if a.keys == nil || a.key.Code != "" {
		return false // it had none when it started
	}
	wait := keyWait
	if at := a.lookedAt.Load(); at != nil {
		wait -= time.Since(*at)
	}
	looked := a.looks.DoChan("key", func() (any, error) {
		a.lookedAt.Store(new(time.Now()))
		defer a.lookedAt.Store(nil)
		in, err := sealed.OpenKeyFileReadOnly(context.Background(), a.keyPath, sealed.WithLogger(slog.New(slog.DiscardHandler)))
		if err == nil && in.KeyIDs().Current != a.keys.Sealer().KeyIDs().Current {
			err = errKeyGone
		}
		return nil, err
	})
	select {
	case is := <-looked:
		return is.Err != nil
	case <-time.After(wait):
		return true
	}
}

// errKeyGone refuses a new key while the one that forge-scout holds is not lost.
var errKeyGone = errors.New("the right key file is not in its place, and forge-scout still has its key: put the file back, and do not stop forge-scout before that")

// keepBackups has as many backups stay from now on as a person has chosen, or all of
// them while the settings do not open.
func (a *app) keepBackups(ctx context.Context) {
	if err := a.backups.Apply(ctx); err != nil {
		a.logger.Warn("backups.settings.unread", "error", err, "detail", "until the settings open again no backup is removed")
	}
}

// remains reports something of an earlier store: a backup, or what else a lost one has left.
func (a *app) remains(ctx context.Context) bool {
	return a.files.Set().Lost() || a.backups.Found(ctx)
}

// nights makes the nightly backups. After a loss the store makes none until a person has chosen
// how to go on. Whoever sets forge-scout up anew has chosen to begin with nothing.
func (a *app) nights(ctx context.Context) error {
	for a.known != nil && a.files.Set().Lost() {
		if people, err := a.known(ctx); err == nil && len(people) > 0 {
			if err = a.files.Set().StartFresh(ctx); err == nil {
				a.watch.Tell(ctx, a.said)
				break
			}
			a.logger.Warn("store.fresh.failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(setUpEvery):
		}
	}
	a.files.Backups.Nights(ctx, a.backups.Night)
	return nil
}

const (
	// setUpEvery is how often forge-scout looks whether somebody has set it up over lost data.
	setUpEvery = 5 * time.Second
	// checkEvery is how often the accounts are read whole. Nothing else notices
	// that a page of them is damaged and nobody can sign in.
	checkEvery = 5 * time.Minute
	// ownCheck is how many of these checks lie between two of the app's own file, which
	// is large. Every round reads much of it anyway.
	ownCheck = int(24 * time.Hour / checkEvery)
)

// check reads the files whole again and again until ctx ends.
func (a *app) check(ctx context.Context) error {
	again := false // the last check of the app's own file could not be made
	for n := 0; ; n++ {
		for name, db := range a.stores() {
			if name == store.Own && n%ownCheck != 1 && !again {
				continue
			}
			if unread := a.whole(ctx, name, db); name == store.Own {
				again = unread
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(checkEvery):
		}
	}
}

// whole reads db whole, and reports whether that could not be done.
func (a *app) whole(ctx context.Context, name string, db *sqlitestore.DB) (unread bool) {
	_, err := db.Check(ctx)
	if ctx.Err() != nil {
		return false
	}
	unread = err != nil && !errors.Is(err, sqlitestore.ErrDamaged)
	if errors.Is(err, sqlitestore.ErrGone) {
		err = nil // its state says so, and says when it is back
	}
	a.faults.tell(a.logger, name, "check", err)
	return unread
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
	return poll.Choices{Unread: v.Repository, NoFindings: v.NoFindings, Branches: v.Branches, Robot: v.Robot, Every: v.Every(), IdleAfter: v.IdleAfter()}
}

// caller is the person behind a request, or whose key it carries.
func caller(ctx context.Context) (id int64, name string) {
	p, ok := accesswire.Principal(ctx)
	if !ok || p.User == nil {
		return 0, ""
	}
	return p.User.ID, p.User.Username
}

// name is what the person behind a request is called.
func name(ctx context.Context) string {
	_, name := caller(ctx)
	return name
}

// modules are what a client's site has beside items and runs.
func modules(c *forgeapi.Client) poll.Modules {
	m := poll.Modules{Findings: findings.Source{}}
	if workflows.Offered(c) {
		m.Workflows = workflows.Source{}
	}
	if mergequeue.Offered(c) {
		m.Queues = mergequeue.Source{}
	}
	return m
}

// unopened is why a call is refused while its file is missing or damaged.
const unopened = "a file of forge-scout does not open"

// refuse answers every request with code.
func refuse(errs httpserver.ErrorResponder, code errcode.Code, why string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		errs(w, r, http.StatusServiceUnavailable, code, why)
	})
}
