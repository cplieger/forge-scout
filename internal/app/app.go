// Package app is forge-scout's own calls: what waits, and the sites it is read
// from.
package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/access/rights"
	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/reading"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forge-scout/internal/waiting"
	"github.com/cplieger/forgeapi/connect"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/appsetup"
	"github.com/cplieger/go/api"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/parts/jobs"
	"github.com/cplieger/go/process/job"
)

// The permissions of the app's own calls.
const (
	ReadItems   = "items.read"
	hideItems   = "items.hide"
	ReadSites   = "sites.read"
	manageSites = "sites.manage"
)

// Permissions are what a person or a key can be allowed.
var Permissions = []rights.Permission{
	{Name: ReadItems, About: "See what waits, with titles from private repositories."},
	{Name: hideItems, About: "Hide what waits, for everybody, and show it again."},
	{Name: ReadSites, About: "See the connected sites, and read them again now."},
	{Name: manageSites, About: "Connect and remove sites. The app asks whatever address is named for one, also in your home network.", Grave: true, Fresh: true},
}

// The jobs, the reading ones each once for every site.
const (
	readPulls  = "read_pulls"
	readIssues = "read_issues"
	readRuns   = "read_runs"
	countDay   = "count_day"
)

// The refusals.
var (
	noEntry     = api.Code{Name: "no_such_entry", Status: 404, About: "Nothing that waits has this id. It may be closed by now."}
	noSite      = api.Code{Name: "no_such_site", Status: 404, About: "No site has this number."}
	siteTaken   = api.Code{Name: "site_taken", Status: 409, About: "This account is connected already. Give its App a new key with sites.new_key, or remove it first."}
	otherApp    = api.Code{Name: "other_app", Status: 409, About: "This key belongs to another App."}
	otherPerson = api.Code{Name: "other_person", Status: 409, About: "This key belongs to somebody else than the one before. Remove the site and connect it anew."}
	keyFailed   = api.Code{Name: "key_not_checked", Status: 502, About: "The site gave no answer about this key, so the old one stays. Try again."}
	badKey      = api.Code{Name: "key_refused", Status: 422, About: "The site does not take this key, so the old one stays."}
)

// App is the app's own part. Fields are set once.
type App struct {
	Reader *reading.Reader
	// Address is the app's own https address, "" while it is not set.
	Address string
	Waiting *api.Kind
	Sites   *api.Kind
	runner  *job.Runner
}

// Kinds are the jobs.
func (a *App) Kinds() []job.Kind {
	kind := func(name string, every, limit time.Duration, work func(context.Context, *job.Run) error) job.Kind {
		return job.Kind{
			Name: name, Work: work, Cadence: job.Every(every), Targets: a.Reader.Targets, Limit: limit, Keep: 3,
			Lane: func(target string) string { return name + "." + target },
		}
	}
	return []job.Kind{
		kind(readPulls, 2*time.Minute, 5*time.Minute, a.Reader.Pulls),
		kind(readIssues, 2*time.Minute, 5*time.Minute, a.Reader.Issues),
		kind(readRuns, 10*time.Minute, 30*time.Minute, a.Reader.Runs),
		{Name: countDay, Work: a.count, Cadence: job.Every(time.Hour), Limit: 5 * time.Minute, Keep: 3},
	}
}

// Calls are the app's calls. runner runs the jobs of Kinds.
func (a *App) Calls(runner *job.Runner, changes *api.Changes) ([]api.Call, error) {
	a.runner = runner
	_, gitHub := a.Reader.Site(gitHubCom)
	made, err := connect.Calls(connect.Config{
		Setups: appsetup.New(gitHub...), Needs: manageSites, Ask: a.ask, Store: a.store,
		Address: func() string { return a.Address }, Codes: []api.Code{siteTaken}, Changes: changes, Log: a.Reader.Log,
	})
	if err != nil {
		return nil, err
	}
	again := func(kind, path, about string) api.Call {
		return jobs.Start(runner, kind, path, ReadSites, about, func(ctx context.Context, in siteRef) (string, any, error) {
			_, err := a.site(ctx, in.ID)
			return strconv.FormatUint(in.ID, 10), nil, err
		}, noSite)
	}
	return append(made,
		api.Call{
			Name: "waiting.list", Method: http.MethodGet, Path: "/api/waiting", Needs: ReadItems, Shows: []string{"waiting"}, Codes: []api.Code{api.InvalidNext, noSite},
			About:  "Lists what waits for you, the most urgent first: failing main branches, pull requests with failed checks or ready to merge, pull requests and issues from others, and what nobody touched for a month. as_of and missing_sources say how fresh that is.",
			Handle: api.Do(a.waiting),
		},
		api.Call{
			Name: "waiting.hide", Method: http.MethodPost, Path: "/api/waiting/{id}/hide", Needs: hideItems, Codes: []api.Code{noEntry},
			About: "Hides an entry for everybody, until something happens in it or it waits for another reason.", Handle: api.Do(a.hide),
		},
		api.Call{
			Name: "waiting.show", Method: http.MethodPost, Path: "/api/waiting/{id}/show", Needs: hideItems, Codes: []api.Code{noEntry},
			About: "Shows a hidden entry again.", Handle: api.Do(a.show),
		},
		api.Call{
			Name: "numbers.list", Method: http.MethodGet, Path: "/api/numbers", Needs: ReadItems, Codes: []api.Code{noSite},
			About: "Lists for each day how many pull requests and issues were open, what waited and why, and how the runs ended. Counted every hour, kept for 25 months.", Handle: api.Do(a.numbers),
		},
		api.Call{
			Name: "sites.list", Method: http.MethodGet, Path: "/api/sites", Needs: ReadSites, Shows: []string{"sites"},
			About: "Lists the accounts that are read, and how the last readings went.", Handle: api.Do(a.sites),
		},
		api.Call{
			Name: "sites.connect", Method: "POST", Path: "/api/sites", Needs: manageSites, Codes: connecting,
			About:  "Connects a GitLab, Gitea, Forgejo or GitHub with a key you made there. The site is asked first what it is, whose key it is and what it can see; with try nothing is kept. For GitHub an App of your own is the better way: github_apps.start or github_apps.by_hand.",
			Handle: api.Do(a.connect),
		},
		api.Call{
			Name: "sites.save", Method: "PUT", Path: "/api/sites/{id}", Needs: manageSites, Codes: []api.Code{noSite},
			About: "Says for whom an account is read, and which repositories are left out.", Handle: api.Do(a.save),
		},
		api.Call{
			Name: "sites.new_key", Method: "PUT", Path: "/api/sites/{id}/key", Needs: manageSites, Codes: []api.Code{noSite, otherApp, otherPerson, badKey, keyFailed},
			About: "Gives a site a new key: of the same GitHub App, or of the same person. The site is asked first whether it fits.", Handle: api.Do(a.newKey),
		},
		api.Call{
			Name: "sites.remove", Method: "DELETE", Path: "/api/sites/{id}", Needs: manageSites, Codes: []api.Code{noSite},
			About: "Removes an account with its key and everything read from it. The App stays at GitHub; its owner deletes it there.", Handle: api.Do(a.remove),
		},
		again(readPulls, "/api/sites/{id}/read-pulls", "Reads the pull requests of an account again now."),
		again(readIssues, "/api/sites/{id}/read-issues", "Reads the issues of an account again now."),
		again(readRuns, "/api/sites/{id}/read-runs", "Reads the workflows of an account again now."),
	), nil
}

const reads = "read"

// may is what an App of a person's own is made for: reading.
var may = map[string]string{"metadata": reads, "pull_requests": reads, "issues": reads, "checks": reads, "statuses": reads, "actions": reads}

const gitHubCom = "https://github.com"

const homepage = "https://github.com/cplieger/forge-scout"

// ask is the App for what a person wants.
func (a *App) ask(_ context.Context, want *connect.GitHubAppWant) (appsetup.Ask, error) {
	server := strings.TrimSuffix(want.Server, "/")
	if server == "" {
		server = gitHubCom
	}
	if server != gitHubCom {
		return appsetup.Ask{}, api.Faulty("server", "not_allowed", gitHubCom)
	}
	if len(want.Wishes) > 0 {
		return appsetup.Ask{}, api.Faulty("wishes", "not_allowed") // it only reads as yet
	}
	name := "forge-scout-" + want.Account
	if len(name) > 34 { // GitHub takes no longer one
		name = strings.TrimRight(name[:34], "-")
	}
	site, _ := a.Reader.Site(server)
	return appsetup.Ask{Site: site, Name: name, Homepage: homepage, Permissions: maps.Clone(may)}, nil
}

// store keeps an App somebody accepted, and begins to read with it.
func (a *App) store(ctx context.Context, app appsetup.App) error { //nolint:gocritic // hugeParam: connect fixes it
	_, err := a.keep(ctx, app.WebBaseURL, &store.Connection{
		Added: time.Now(), Asked: app.Permissions, ClientID: app.ClientID, AppName: app.Name, InstallURL: app.InstallURL, Product: "github",
		Account: app.OwnerLogin, App: app.ID, Owner: app.OwnerID, Org: app.OwnerIsOrg,
	}, app.Key)
	return err
}

// read begins all readings of a site. When they cannot begin now, the clock
// begins them.
func (a *App) read(ctx context.Context, id uint64) {
	by := job.ByTime
	if who := api.Caller(ctx); who != nil {
		by = who.ID
	}
	for _, kind := range []string{readPulls, readIssues, readRuns} {
		if _, _, err := a.runner.Start(ctx, kind, strconv.FormatUint(id, 10), by, nil); err != nil {
			a.Reader.Log.Warn("a reading did not begin", "reading", kind, "error", err)
		}
	}
}

func (a *App) site(ctx context.Context, id uint64) (conn store.Connection, err error) {
	err = a.Reader.DB.View(ctx, func(tx *bolttable.ReadTx) error {
		var found bool
		if conn, found, err = store.Connections.Get(tx, id); err == nil && !found {
			err = api.Refuse(noSite, "")
		}
		return err
	})
	return conn, err
}

func (a *App) sites(ctx context.Context, _ struct{}) (SiteList, error) {
	out := SiteList{Items: []SiteEntry{}}
	err := a.Reader.DB.View(ctx, func(tx *bolttable.ReadTx) error {
		return store.Connections.Scan(tx, bolttable.Range{}, func(id uint64, c *store.Connection) (bool, error) {
			e, err := siteEntry(tx, id, c)
			out.Items = append(out.Items, e)
			return true, err
		})
	})
	return out, err
}

func siteEntry(tx *bolttable.ReadTx, id uint64, c *store.Connection) (SiteEntry, error) {
	server, _, err := store.Servers.Get(tx, c.Server)
	repos, repoErr := store.ReposOf(tx, id)
	pulls, _, pullErr := store.Readings.Get(tx, store.ReadingID{Connection: id, Kind: store.Pulls})
	issues, _, issueErr := store.Readings.Get(tx, store.ReadingID{Connection: id, Kind: store.Issues})
	runs, _, runErr := store.Readings.Get(tx, store.ReadingID{Connection: id, Kind: store.Runs})
	return SiteEntry{
		ID: id, Server: server.Address, Account: c.Account, Organization: c.Org, Product: cmp.Or(c.Product, "github"), Accounts: c.Read(), AppName: c.AppName, AppNumber: c.App,
		InstallLink: c.InstallURL, Added: c.Added, You: c.Person(), Permissions: c.Asked, MissingPermissions: slices.Concat([]string{}, pulls.Lacks), Repositories: len(repos), LeftOut: slices.Sorted(maps.Values(c.LeftOut)), Pulls: readingOf(pulls), Issues: readingOf(issues), Runs: readingOf(runs),
	}, errors.Join(err, repoErr, pullErr, issueErr, runErr)
}

// change is one save of a site.
func (a *App) change(ctx context.Context, id uint64, edit func(*store.Connection)) error {
	err := a.Reader.DB.Update(ctx, func(tx *bolttable.Tx) error {
		conn, found, err := store.Connections.Get(tx.Read(), id)
		if err != nil {
			return err
		}
		if !found {
			return api.Refuse(noSite, "")
		}
		edit(&conn)
		return store.Connections.Put(tx, id, &conn)
	})
	if err == nil {
		a.Sites.Changed()
		a.Waiting.Changed()
	}
	return err
}

type siteEdit struct {
	siteRef
	Body SiteEdit
}

func (a *App) save(ctx context.Context, in siteEdit) (api.None, error) {
	return api.None{}, a.saveSite(ctx, in)
}

type siteKey struct {
	siteRef
	Body SiteKey
}

func (a *App) newKey(ctx context.Context, in siteKey) (api.None, error) {
	key := masked.NewSecret(strings.TrimSpace(in.Body.Key))
	conn, err := a.site(ctx, in.ID)
	if err != nil {
		return api.None{}, err
	}
	var server store.Server
	err = a.Reader.DB.View(ctx, func(tx *bolttable.ReadTx) (err error) {
		server, _, err = store.Servers.Get(tx, conn.Server)
		return err
	})
	if err != nil {
		return api.None{}, err
	}
	if failed := a.fits(ctx, server.Address, &conn, key); failed != nil {
		return api.None{}, failed
	}
	text, err := a.Reader.Sealer.Seal(conn.Purpose(), []byte(key.Reveal()))
	if err != nil {
		return api.None{}, err
	}
	if err := a.change(ctx, in.ID, func(c *store.Connection) { c.Key = text }); err != nil {
		return api.None{}, err
	}
	a.Reader.Forget(in.ID)
	a.read(ctx, in.ID)
	return api.None{}, nil
}

// fits asks the site whether key is of the same App or person as before.
func (a *App) fits(ctx context.Context, address string, conn *store.Connection, key masked.Secret) error {
	site, opts := a.Reader.Site(address)
	var err error
	if conn.App != 0 {
		err = appsetup.CheckKey(ctx, site, sites.AppOf(address, conn), key, opts...)
	} else {
		var client *sites.Client
		if client, err = sites.OpenKey(ctx, site, conn, key, opts...); err == nil {
			client.Close()
			if client.ID != conn.Owner {
				return api.Refuse(otherPerson, "")
			}
		}
	}
	switch _, refused := errors.AsType[*forgeapi.Error](err); {
	case errors.Is(err, appsetup.ErrOtherApp):
		return api.Refuse(otherApp, "")
	case sites.Code(err) == sites.CodeKeyRefused:
		return api.Refuse(badKey, "")
	case refused:
		return api.Refuse(keyFailed, "")
	}
	return err
}

func (a *App) remove(ctx context.Context, in siteRef) (api.None, error) {
	err := a.Reader.DB.Update(ctx, func(tx *bolttable.Tx) error {
		found, err := store.DropConnection(tx, in.ID)
		if err == nil && !found {
			err = api.Refuse(noSite, "")
		}
		return err
	})
	if err == nil {
		a.Reader.Removed(in.ID)
		a.Sites.Changed()
		a.Waiting.Changed()
	}
	return api.None{}, err
}

// waiting answers one page of what waits. The position of a page is its last
// entry's place in the order, so that entries which come and go in between
// neither repeat nor hide another.
func (a *App) waiting(ctx context.Context, in waitingAsk) (api.List[WaitingItem], error) {
	out := api.List[WaitingItem]{Items: []WaitingItem{}}
	after, err := placeOf(in.Position)
	if err != nil {
		return out, err
	}
	var all []waiting.Item
	err = a.Reader.DB.View(ctx, func(tx *bolttable.ReadTx) (err error) {
		if out.Freshness, err = fresh(tx, in.Site); err != nil {
			return err
		}
		all, err = waiting.All(tx, time.Now())
		return err
	})
	if err != nil {
		return out, err
	}
	reasons := map[string]int{}
	total, hidden := 0, 0
	for i := range all {
		item := &all[i]
		if in.Site != 0 && item.Connection != in.Site {
			continue
		}
		if item.Hidden {
			hidden++
		}
		if item.Hidden == in.Hidden && in.counts(item, reasons) {
			total++
			add(&out, item, after, in.Limit)
		}
	}
	out.Total, out.Counts = &total, map[string]map[string]int{"reason": reasons, "hidden": {"yes": hidden}}
	return out, nil
}

// counts adds the reasons of item to reasons, and answers whether it has one
// that is asked for.
func (in *waitingAsk) counts(item *waiting.Item, reasons map[string]int) bool {
	for _, r := range item.Reasons {
		reasons[string(r)]++
	}
	return len(in.Reason) == 0 || slices.ContainsFunc(item.Reasons, func(r waiting.Reason) bool { return slices.Contains(in.Reason, r) })
}

// add puts an item that stands behind after on the page, or says where the
// next page begins when this one is full.
func add(page *api.List[WaitingItem], item, after *waiting.Item, limit int) {
	switch {
	case after != nil && waiting.Before(item, after) <= 0:
	case len(page.Items) < limit:
		page.Items = append(page.Items, entry(item))
	case page.Next == nil:
		next := placeAfter(&page.Items[limit-1])
		page.Next = &next
	}
}

// place is where an entry stands in the order.
type place struct {
	Since  time.Time      `json:"s"`
	Reason waiting.Reason `json:"r"`
	ID     string         `json:"i"`
}

func placeAfter(last *WaitingItem) string {
	p := place{Reason: last.Reasons[0], ID: last.ID}
	if last.Since != nil {
		p.Since = *last.Since
	}
	text, _ := json.Marshal(p) // a time and two words
	return string(text)
}

// placeOf is the place a page says it ended at, nil for the start.
func placeOf(position string) (*waiting.Item, error) {
	if position == "" {
		return nil, nil //nolint:nilnil // no position is the start
	}
	var p place
	if err := json.Unmarshal([]byte(position), &p); err != nil || !slices.Contains(p.Reason.Values(), string(p.Reason)) {
		return nil, api.Refuse(api.InvalidNext, "")
	}
	return &waiting.Item{Since: p.Since, Reasons: []waiting.Reason{p.Reason}, ID: p.ID}, nil
}

// fresh says how old the readings are and what is missing, for one site or
// for all.
func fresh(tx *bolttable.ReadTx, only uint64) (api.Freshness, error) {
	var out api.Freshness
	connected, err := store.All(tx, store.Connections, bolttable.Range{})
	if err != nil {
		return out, err
	}
	if _, known := connected[only]; only != 0 && !known {
		return out, api.Refuse(noSite, "")
	}
	if len(connected) == 0 { // an empty list must not look as if nothing waited
		out.Missing = []string{"no account is connected"}
	}
	for id := range connected {
		if only != 0 && id != only {
			continue
		}
		site := connected[id]
		host, err := placeOfSite(tx, &site)
		if err != nil {
			return out, err
		}
		if err := freshSite(tx, id, host, site.Account, &out); err != nil {
			return out, err
		}
	}
	slices.Sort(out.Missing)
	return out, nil
}

// placeOfSite is what stands before an account in a sentence: the site's
// address, where it is not github.com.
func placeOfSite(tx *bolttable.ReadTx, c *store.Connection) (string, error) {
	server, _, err := store.Servers.Get(tx, c.Server)
	host := strings.TrimPrefix(strings.TrimPrefix(server.Address, "https://"), "http://")
	if host == "github.com" {
		return "", err
	}
	return host + "/", err
}

func freshSite(tx *bolttable.ReadTx, id uint64, host, account string, out *api.Freshness) error {
	for _, kind := range store.Kinds {
		r, _, err := store.Readings.Get(tx, store.ReadingID{Connection: id, Kind: kind})
		if err != nil {
			return err
		}
		if whole := when(r.Whole); whole != nil && (out.AsOf == nil || whole.Before(*out.AsOf)) {
			out.AsOf = whole
		}
		gaps, err := gapsOf(tx, id, host, account, kind, &r)
		if err != nil {
			return err
		}
		out.Missing = append(out.Missing, gaps...)
	}
	return nil
}

// gapsOf names what the last reading of a kind did not bring.
func gapsOf(tx *bolttable.ReadTx, id uint64, host, account, kind string, r *store.Reading) (gaps []string, err error) {
	if r.Code != "" || r.Whole.IsZero() {
		if gaps, err = refused(tx, id, host, kind, r.Code); err != nil {
			return nil, err
		}
		for _, one := range r.Accounts {
			gaps = append(gaps, host+one+": "+kind)
		}
		if len(gaps) == 0 {
			gaps = []string{host + account + ": " + kind}
		}
	}
	if kind == store.Pulls { // all readings go through the same App
		for _, permission := range r.Lacks {
			gaps = append(gaps, host+account+": "+permission)
		}
	}
	return gaps, nil
}

// refused names the repositories of a site whose runs could not be read, when
// it is them and not the whole site: at most 20, else it is.
func refused(tx *bolttable.ReadTx, site uint64, host, kind, code string) ([]string, error) {
	if kind != store.Runs || sites.OfAll(code) {
		return nil, nil
	}
	repos, err := store.ReposOf(tx, site)
	var out []string
	for id := range repos {
		if repo := repos[id]; repo.RunsCode != "" {
			out = append(out, host+repo.Path+": "+kind)
		}
	}
	if len(out) > 20 {
		out = nil
	}
	return out, err
}
