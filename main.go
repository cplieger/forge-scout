// forge-scout lists what waits for you at GitHub, GitLab, Gitea and Forgejo.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/cplieger/access/door"
	"github.com/cplieger/access/rights"
	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/bolttable/v2/copies"
	"github.com/cplieger/forge-scout/internal/app"
	"github.com/cplieger/forge-scout/internal/reading"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/api"
	"github.com/cplieger/go/api/serve"
	"github.com/cplieger/go/core/sealed"
	copycalls "github.com/cplieger/go/parts/copies"
	"github.com/cplieger/go/parts/jobs"
	"github.com/cplieger/go/parts/problems"
	"github.com/cplieger/go/process/command"
	"github.com/cplieger/go/process/health"
	"github.com/cplieger/go/process/job"
	"github.com/cplieger/go/process/measure"
	"github.com/cplieger/go/process/problem"
)

// version is the app's, set when it is built.
var version = "dev"

const appName = "forge-scout"

// callsVersion is the version of the calls, see api.Compare.
const callsVersion = "0.1"

//go:generate go run . describe openapi.json

// description is what describe wrote, so that the running app has the comments
// of its types.
//
//go:embed openapi.json
var description []byte

// ops is where the app answers for its own health, inside its container.
const ops = "127.0.0.1:9090"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := start(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

func start(ctx context.Context, args []string) int {
	set := settingsFrom(os.Getenv)
	switch {
	case len(args) == 1 && args[0] == "health":
		return health.Command(ctx, os.Stderr, ops)
	case len(args) == 2 && args[0] == "describe":
		return failed(os.Stderr, describe(ctx, args[1]))
	case len(args) > 0:
		return command.Run(ctx, command.Env{In: os.Stdin, Out: os.Stdout, Err: os.Stderr, Describe: description, Socket: set.socket(), Stopped: stoppedCommands(&set)}, args)
	}
	return failed(os.Stderr, run(ctx, &set))
}

func failed(to io.Writer, err error) int {
	if err == nil {
		return 0
	}
	fmt.Fprintln(to, "forge-scout:", err)
	return 1
}

// settings are what the container says. Everything else is set by calls.
type settings struct {
	data, url, proxySecret string
	copies                 string // the folder they are made in
	https, plain           string
	proxies, home          []string
}

func settingsFrom(env func(string) string) settings {
	or := func(name, other string) string {
		if v := env(name); v != "" {
			return v
		}
		return other
	}
	list := func(name string) []string {
		return strings.FieldsFunc(env(name), func(r rune) bool { return r == ',' || r == ' ' })
	}
	data := or("FORGE_SCOUT_DATA", "/data")
	return settings{
		data: data, copies: or("FORGE_SCOUT_COPIES", filepath.Join(data, "copies")), url: strings.TrimSuffix(env("FORGE_SCOUT_URL"), "/"), proxySecret: env("FORGE_SCOUT_PROXY_SECRET"),
		proxies: list("FORGE_SCOUT_PROXIES"), home: list("FORGE_SCOUT_HOME"),
		https: or("FORGE_SCOUT_HTTPS", ":8443"), plain: or("FORGE_SCOUT_PLAIN", ":8080"),
	}
}

func (s *settings) socket() string { return filepath.Join(s.data, "app.sock") }

// scout is the app with everything it consists of.
type scout struct {
	db       *bolttable.DB
	door     *door.Door
	runner   *job.Runner
	problems *problem.List
	api      *api.API
	restart  func() // ends the app, so that its container starts it again
}

// openScout opens the files in the data folder and makes the calls. site is how
// the site at an address is reached.
func openScout(ctx context.Context, set *settings, sealer *sealed.Sealer, log *slog.Logger, site func(string) (forgeapi.Connection, []forgeapi.Option)) (*scout, error) {
	s := &scout{restart: func() {}}
	if err := s.open(ctx, set, sealer, log, site); err != nil {
		return nil, errors.Join(err, s.close())
	}
	return s, nil
}

func (s *scout) open(ctx context.Context, set *settings, sealer *sealed.Sealer, log *slog.Logger, site func(string) (forgeapi.Connection, []forgeapi.Option)) (err error) {
	changes := api.NewChanges(version)
	own := slices.Concat(app.Permissions, []rights.Permission{
		{Name: jobs.Read.Name, About: jobs.Read.About},
		{Name: jobs.Stop.Name, About: jobs.Stop.About},
		{Name: problems.Read.Name, About: problems.Read.About},
		{Name: copycalls.Read.Name, About: copycalls.Read.About},
		{Name: copycalls.Make.Name, About: copycalls.Make.About, Grave: true, Fresh: true},
		{Name: copycalls.Restore.Name, About: copycalls.Restore.About, Grave: true, Fresh: true},
	})
	if s.door, err = door.Open(ctx, door.Options{
		Path: set.file(accountsFile), App: "forgescout", Site: set.url, Sealer: sealer, Permissions: own, Changes: changes, Log: log,
	}); err != nil {
		return err
	}
	if s.db, err = store.Open(ctx, set.file(appFile), sealer, version, log); err != nil {
		return err
	}
	a := &app.App{Address: set.url, Waiting: changes.Kind("waiting", app.ReadItems), Sites: changes.Kind("sites", app.ReadSites)}
	var problemCalls, jobCalls []api.Call
	s.problems, problemCalls = problems.New(problem.Config{Log: log, Kinds: append(slices.Clone(reading.Problems), copyProblem,
		problem.ProblemKind{Code: serve.CallersUnseen, About: serve.CallersUnseenAbout})}, changes)
	a.Reader = &reading.Reader{
		DB: s.db, Sealer: sealer, Problems: s.problems, Log: log,
		Site: func(address string) (forgeapi.Connection, []forgeapi.Option) {
			conn, opts := site(address)
			return conn, append([]forgeapi.Option{forgeapi.WithLogger(log)}, opts...)
		},
		Changed: func() { a.Waiting.Changed(); a.Sites.Changed() },
	}
	copySet := set.set(copies.Store{DB: s.db, Name: appFile}, s.door.Store())
	if s.runner, jobCalls, err = jobs.New(ctx, job.Config{Store: store.Jobs.In(s.db), Kinds: append(a.Kinds(), copying(copySet, s.problems)), Log: log}, changes); err != nil {
		return err
	}
	calls, err := a.Calls(s.runner, changes)
	if err != nil {
		return err
	}
	s.api, err = api.New(api.Config{
		Title: appName, Version: callsVersion, Description: description, Changes: changes, Log: log,
		Permissions: s.door.Permissions(), Guard: s.door.Guard, GuardCodes: door.GuardCodes(), FieldCodes: door.FieldCodes(),
		Calls: slices.Concat(s.door.Calls(), jobCalls, problemCalls, s.copyCalls(copySet, log), calls),
	})
	return err
}

func (s *scout) close() (err error) {
	if s.door != nil {
		err = s.door.Close()
	}
	if s.db != nil {
		err = errors.Join(err, s.db.Close(context.Background()))
	}
	return err
}

// openKey opens the key file of the stored secrets, and makes one only for an
// app that has no data yet: a new one beside old data could open none of it.
func openKey(data string) (*sealed.KeyFile, error) {
	return sealed.KeyFileFor(keyFile(data), filepath.Join(data, accountsFile), filepath.Join(data, appFile))
}

func keyFile(data string) string { return filepath.Join(data, "key", "forge-scout.key") }

func plainSite(address string) (forgeapi.Connection, []forgeapi.Option) {
	return forgeapi.Connection{WebBaseURL: address}, nil
}

// help names the setting for what stands in front of the calls and refuses.
var help = map[string]string{ //nolint:gosec // G101: names of settings, no secret
	"host_not_allowed":   "Set FORGE_SCOUT_URL to this address.",
	"home_unproven":      "Such a network is named in FORGE_SCOUT_HOME.",
	"proxy_secret_wrong": "In the app it is FORGE_SCOUT_PROXY_SECRET.",
}

func run(ctx context.Context, set *settings) (err error) {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	key, err := openKey(set.data)
	if err != nil {
		return err
	}
	s, err := openScout(ctx, set, key.Sealer(), log, plainSite)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.close()) }()

	numbers := measure.New("forge_scout", version, log)
	s.problems.Numbers(numbers)
	conf := serve.Config{
		Name: appName, Data: set.data, HTTPS: set.https, Plain: set.plain, Ops: ops, Cookies: s.door.Cookies(),
		Proxies: set.proxies, ProxySecret: set.proxySecret, Home: set.home, Count: numbers.Requests(), Metrics: numbers, Ready: s.db.Err, Log: log,
		// A key GitHub refuses is a problem to show; only what a restart repairs stands here.
		Health: health.Handler(health.Check{Name: "a reading does not end", OK: s.runner.OK}, health.Check{Name: "the store cannot be written", OK: func() bool { return s.db.Err() == nil }}),
		Help:   help,
		Blind:  func() { s.problems.Set(serve.CallersUnseen, "", nil) },
	}
	if set.url != "" {
		conf.PublicURLs = []string{set.url}
	}
	ctx, s.restart = context.WithCancel(ctx)
	defer s.restart()
	server, err := serve.Open(ctx, s.api, conf)
	if err != nil {
		return err
	}
	log.Info("forge-scout runs", "version", version, "https", server.HTTPS.String(), "plain", server.Plain.String())
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var side sync.WaitGroup
	side.Go(func() { s.runner.Run(ctx) })
	side.Go(func() {
		if failed := command.Serve(ctx, set.socket(), s.api.For(s.door.ServerGuard), log); failed != nil {
			log.Error("the commands do not work", "error", failed)
		}
	})
	err = server.Run()
	stop()
	side.Wait()
	return err
}

// describe writes the description of the calls to path.
func describe(ctx context.Context, path string) error {
	dir, err := os.MkdirTemp("", appName)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	s, err := openScout(ctx, &settings{data: dir, copies: filepath.Join(dir, "copies")}, sealed.NewEphemeral(), slog.New(slog.DiscardHandler), plainSite)
	if err != nil {
		return err
	}
	text, _, err := s.api.Generate()
	if failed := errors.Join(err, s.close()); failed != nil {
		return failed
	}
	return os.WriteFile(path, text, 0o600) //nolint:gosec // G703: whoever builds the app names the file
}
