// Package store is what forge-scout keeps in its one file: the connections a
// person made, and beside them what was read from the sites, which can be
// thrown away and read again.
package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/bolttable/v2/ordkey"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/parts/jobtable"
)

// Connection is what is read from a site with one key: the account of a GitHub
// App, or the accounts somebody named for a key of theirs. It is found by its
// number, which no other connection ever gets.
type Connection struct {
	Added time.Time `json:"added"`
	// Asked are the permissions the App was made with, against which a missing
	// one shows.
	Asked map[string]string `json:"asked"`
	// Accounts are the accounts somebody named for a pasted key; empty for the
	// one behind the key or the App, whatever it is called today.
	Accounts []string `json:"accounts,omitempty"`
	// Certificate is the site's own authority, as PEM, where it has one.
	Certificate string `json:"certificate,omitempty"`
	Product     string `json:"product,omitempty"` // what the site runs
	// Key is the App's private key or the pasted one, sealed.
	Key        string `json:"key"`
	ClientID   string `json:"client_id"`
	AppName    string `json:"app_name"`
	InstallURL string `json:"install_url,omitempty"`
	// Account is the login as the site said it last; Owner stays when the
	// account is renamed.
	Account string `json:"account"`
	// You is the login of the person this installation belongs to, so that
	// what they opened themselves is not shown as somebody else's. Empty while
	// nobody said it.
	You string `json:"you,omitempty"`
	// LeftOut are the repositories somebody does not want to see, by the site's
	// number, with what each was called then.
	LeftOut map[int64]string `json:"left_out,omitempty"`
	Server  uint64           `json:"server"`
	App     int64            `json:"app"`
	Owner   int64            `json:"owner"`
	Org     bool             `json:"org,omitempty"`
	// Unencrypted says that the site is asked over plain http.
	Unencrypted bool `json:"unencrypted,omitempty"`
}

// Read are the accounts that are read.
func (c *Connection) Read() []string {
	if c.App != 0 || len(c.Accounts) == 0 {
		return []string{c.Account}
	}
	return c.Accounts
}

// Person is the login of the one the account is read for, "" while nobody said
// it. A personal account is its person's.
func (c *Connection) Person() string {
	if c.You == "" && !c.Org {
		return c.Account
	}
	return c.You
}

// Server is one site, by its web address. The number stands in the key of
// everything read from it, since two sites can both have a repository 42.
type Server struct {
	Address string `json:"address"`
}

// RepoID names a repository for good: the site, and the site's own number,
// which a rename and a move keep.
type RepoID struct {
	Server uint64
	Repo   int64
}

// Repository is a repository a connection reads. An archived one is not kept.
type Repository struct {
	// Read is when the reading began that wrote this.
	Read time.Time `json:"read"`
	// Found is when the reading began that saw it first: none before it holds
	// anything of this repository.
	Found time.Time `json:"found,omitzero"`
	// RunsRead is when the last whole reading of its runs began, zero before
	// the first.
	RunsRead time.Time `json:"runs_read,omitzero"`
	// RunsPending is when the oldest run began that was not finished then.
	RunsPending time.Time `json:"runs_pending,omitzero"`
	Path        string    `json:"path"`
	Branch      string    `json:"branch"` // the main one
	// RunsOlder is when the runs that lie further back than an ordinary
	// reading goes were asked for last.
	RunsOlder time.Time `json:"runs_older,omitzero"`
	// RunsCode says why its runs were not read the last time, "" when they were.
	RunsCode   string `json:"runs_code,omitempty"`
	Connection uint64 `json:"connection"`
	Private    bool   `json:"private,omitempty"`
}

// NumberID names a pull request or an issue.
type NumberID struct {
	RepoID
	Number int64
}

// Checks is what the checks of a pull request say together.
type Checks string

// The answers. ChecksUnknown is never shown as passing.
const (
	ChecksUnknown    Checks = "unknown"
	ChecksNone       Checks = "none"
	ChecksPassing    Checks = "passing"
	ChecksFailing    Checks = "failing"
	ChecksPending    Checks = "pending"
	ChecksNotAllowed Checks = "not_allowed"
	// ChecksUnread is never stored: what was known of the same version stands.
	ChecksUnread Checks = "unread"
)

// Pull is an open pull request.
type Pull struct {
	Read    time.Time `json:"read"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Title   string    `json:"title"`
	Author  string    `json:"author"`
	URL     string    `json:"url"`
	Head    string    `json:"head"`
	Target  string    `json:"target"`
	// Reviewers are the logins of those whose review is still asked for, and
	// Assignees of those it is assigned to.
	Reviewers []string `json:"reviewers,omitempty"`
	Assignees []string `json:"assignees,omitempty"`
	Checks    Checks   `json:"checks"`
	Machine   bool     `json:"machine,omitempty"` // a machine opened it
	Draft     bool     `json:"draft,omitempty"`
	// Mergeable says that the site would merge it as it stands, and Merges that
	// it will do so by itself.
	Mergeable bool `json:"mergeable,omitempty"`
	Merges    bool `json:"merges,omitempty"`
}

// Issue is an open issue.
type Issue struct {
	Read    time.Time `json:"read"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Title   string    `json:"title"`
	Author  string    `json:"author"`
	URL     string    `json:"url"`
	// Assignees are the logins of those it is assigned to.
	Assignees []string `json:"assignees,omitempty"`
	Machine   bool     `json:"machine,omitempty"` // a machine opened it
}

// Hidden is an entry somebody hid, and how it stood then.
type Hidden struct {
	At time.Time `json:"at"`
	// Mark is when something happened in it last.
	Mark time.Time `json:"mark,omitzero"`
	By   string    `json:"by"`
	// Reasons are those it waited for.
	Reasons []string `json:"reasons"`
	// ForGood hides it whatever comes.
	ForGood bool `json:"for_good,omitempty"`
}

// Name is what an entry is called in the list and in Entries.
func (id NumberID) Name(kind string) string {
	return fmt.Sprintf("%s.%d.%d.%d", kind, id.Server, id.Repo, id.Number)
}

// The kinds of entries with a number, as Name takes them.
const (
	PullName  = "pull"
	IssueName = "issue"
)

// WorkflowID names a workflow by its file, since its name can change.
type WorkflowID struct {
	RepoID
	Path string
}

// Name is what a workflow is called in the list.
func (id WorkflowID) Name() string {
	return fmt.Sprintf("workflow.%d.%d.%s", id.Server, id.Repo, id.Path)
}

// Workflow is a workflow and how it stands on the main branch.
type Workflow struct {
	Read time.Time `json:"read"`
	// Verdict is the newest finished run there, nil before the first.
	Verdict *Verdict `json:"verdict,omitempty"`
	Name    string   `json:"name"`
	URL     string   `json:"url,omitempty"`
	// Branch is the main branch the verdict is about.
	Branch string `json:"branch,omitempty"`
	// Seen is when the newest run of it began, whatever became of it; only where
	// the site has no list of workflows.
	Seen time.Time `json:"seen,omitzero"`
	// SwitchedOff says that GitHub switched it off because nothing happened in
	// the repository for 60 days.
	SwitchedOff bool `json:"switched_off,omitempty"`
}

// Verdict is how a run ended, and the failures it stands in.
type Verdict struct {
	Created time.Time `json:"created"`
	// Before are the failures the run followed, nil where nobody saw what was
	// before it. They are needed when the same run is started again.
	Before  *Failures `json:"before,omitempty"`
	URL     string    `json:"url"`
	Now     Failures  `json:"now"`
	Run     int64     `json:"run"`
	Name    string    `json:"name,omitempty"` // the workflow, as the run calls it
	Failing bool      `json:"failing,omitempty"`
}

// Failures are failed runs one after another, without a good one between.
type Failures struct {
	Since time.Time `json:"since,omitzero"`
	Count int       `json:"count,omitempty"`
	// AtLeast says that nobody saw the first one.
	AtLeast bool `json:"at_least,omitempty"`
}

// DayID names what was counted of a repository on a day, such as 2026-12-31.
type DayID struct {
	Day string
	RepoID
}

// Day is how much there was in a repository on one day.
type Day struct {
	Open *Counted `json:"open,omitempty"` // nil where nobody counted it
	Runs *Ended   `json:"runs,omitempty"` // nil where nobody read them
	// Path is what the repository was called when the day was written first, and
	// Connection the one that read it then.
	Path       string `json:"path"`
	Connection uint64 `json:"connection"`
}

// Counted is what was open at the last count of a day.
type Counted struct {
	// Waiting is what waited: how many of each kind for each reason, the most
	// urgent one counts.
	Waiting map[string]map[string]int `json:"waiting,omitempty"`
	// Missing are the readings that were too old then, and what the key could
	// not see.
	Missing []string `json:"missing,omitempty"`
	Pulls   int      `json:"pulls,omitempty"`
	Issues  int      `json:"issues,omitempty"`
}

// Ended is how the runs ended that began on a day.
type Ended struct {
	Passed int `json:"passed,omitempty"`
	Failed int `json:"failed,omitempty"`
	Other  int `json:"other,omitempty"` // cancelled, skipped and the like
	// Unfinished had not ended when they were read last.
	Unfinished int `json:"unfinished,omitempty"`
}

// ReadingID names one of a connection's readings.
type ReadingID struct {
	Kind       string // one of Kinds
	Connection uint64
}

// The readings of a connection.
const (
	Pulls  = "pulls"
	Issues = "issues"
	Runs   = "runs"
)

// Kinds are all of them.
var Kinds = []string{Pulls, Issues, Runs}

// Reading is how a reading went last.
type Reading struct {
	Tried time.Time `json:"tried"`          // when the last one began
	Whole time.Time `json:"whole,omitzero"` // when the last one began that read everything
	Code  string    `json:"code,omitempty"` // why the last one was not whole
	// Accounts are those that could not be read, by name.
	Accounts []string `json:"accounts,omitempty"`
	// Lacks are the permissions the App was made for and does not have, or what
	// a pasted key may not see.
	Lacks []string `json:"lacks,omitempty"`
}

// The tables. What stands in kept is in every copy; what stands in fetched may
// be emptied by an update and is read again.
var (
	schema  = bolttable.Must(bolttable.NewSchema("forge-scout"))
	kept    = bolttable.Must(schema.Namespace("kept", bolttable.NamespaceOptions{ID: "forge-scout"}))
	fetched = bolttable.Must(schema.Namespace("fetched", bolttable.NamespaceOptions{ID: "forge-scout.fetched", Clearable: true}))

	Connections = table(kept, "connections", bolttable.Uint64Key{}, bolttable.JSON[Connection]())
	Servers     = table(kept, "servers", bolttable.Uint64Key{}, bolttable.JSON[Server]())
	Days        = table(kept, "days", dayKey, bolttable.JSON[Day]())
	HiddenOnes  = table(kept, "hidden", bolttable.StringKey{}, bolttable.JSON[Hidden]())
	Jobs        = bolttable.Must(jobtable.Define(kept, "forge-scout.jobs"))

	Repositories = table(fetched, "repositories", repoKey, bolttable.JSON[Repository]())
	PullRequests = table(fetched, "pulls", pullKey, bolttable.JSON[Pull]())
	OpenIssues   = table(fetched, "issues", pullKey, bolttable.JSON[Issue]())
	Workflows    = table(fetched, "workflows", workflowKey, bolttable.JSON[Workflow]())
	Readings     = table(fetched, "readings", readingKey, bolttable.JSON[Reading]())

	// An account is read once, whichever way.
	_ = bolttable.Must(bolttable.DefineIndex(Connections, "account", bolttable.IndexOptions{Unique: true, Revision: "2"},
		func(_ uint64, c *Connection) (out []bolttable.Entry, err error) {
			for _, account := range c.Read() {
				out = append(out, bolttable.Entry{Key: ordkey.AppendString(ordkey.AppendUint64(nil, c.Server), strings.ToLower(account))})
			}
			return out, nil
		}))
	byAddress = bolttable.Must(bolttable.DefineIndex(Servers, "address", bolttable.IndexOptions{Unique: true},
		func(_ uint64, s *Server) ([]bolttable.Entry, error) {
			return []bolttable.Entry{{Key: []byte(s.Address)}}, nil
		}))
)

func table[K, V any](ns *bolttable.Namespace, name string, key bolttable.KeyCodec[K], value bolttable.Codec[V]) *bolttable.Table[K, V] {
	return bolttable.Must(bolttable.DefineTable(ns, name, key, value, bolttable.TableOptions{ID: "forge-scout." + name}))
}

func appendRepo(dst []byte, id RepoID) []byte {
	return ordkey.AppendInt64(ordkey.AppendUint64(dst, id.Server), id.Repo)
}

func readRepo(r *ordkey.Reader) (id RepoID, err error) {
	if id.Server, err = r.ReadUint64(); err == nil {
		id.Repo, err = r.ReadInt64()
	}
	return id, err
}

var (
	repoKey = bolttable.OrderedKey("forge-scout.repository", appendRepo, readRepo)
	pullKey = bolttable.OrderedKey("forge-scout.pull",
		func(dst []byte, id NumberID) []byte { return ordkey.AppendInt64(appendRepo(dst, id.RepoID), id.Number) },
		func(r *ordkey.Reader) (id NumberID, err error) {
			if id.RepoID, err = readRepo(r); err == nil {
				id.Number, err = r.ReadInt64()
			}
			return id, err
		})
	workflowKey = bolttable.OrderedKey("forge-scout.workflow",
		func(dst []byte, id WorkflowID) []byte {
			return ordkey.AppendString(appendRepo(dst, id.RepoID), id.Path)
		},
		func(r *ordkey.Reader) (id WorkflowID, err error) {
			if id.RepoID, err = readRepo(r); err == nil {
				id.Path, err = r.ReadString()
			}
			return id, err
		})
	dayKey = bolttable.OrderedKey("forge-scout.day",
		func(dst []byte, id DayID) []byte { return appendRepo(ordkey.AppendString(dst, id.Day), id.RepoID) },
		func(r *ordkey.Reader) (id DayID, err error) {
			if id.Day, err = r.ReadString(); err == nil {
				id.RepoID, err = readRepo(r)
			}
			return id, err
		})
	readingKey = bolttable.OrderedKey("forge-scout.reading",
		func(dst []byte, id ReadingID) []byte {
			return ordkey.AppendString(ordkey.AppendUint64(dst, id.Connection), id.Kind)
		},
		func(r *ordkey.Reader) (id ReadingID, err error) {
			if id.Connection, err = r.ReadUint64(); err == nil {
				id.Kind, err = r.ReadString()
			}
			return id, err
		})
)

// InRepo is the range of everything that belongs to a repository.
func InRepo(id RepoID) bolttable.Range { return bolttable.Range{Prefix: appendRepo(nil, id)} }

// Between is the range of the days from first on that come before end.
func Between(first, end string) bolttable.Range {
	return bolttable.Range{From: ordkey.AppendString(nil, first), To: ordkey.AppendString(nil, end)}
}

// ServerNumber is the number of the site at address, given now if it has none.
func ServerNumber(tx *bolttable.Tx, address string) (uint64, error) {
	address = strings.ToLower(strings.TrimSuffix(address, "/"))
	hit, found, err := byAddress.Lookup(tx.Read(), []byte(address))
	if err != nil || found {
		return hit.RowKey, err
	}
	n, err := Servers.NextID(tx)
	if err != nil {
		return 0, err
	}
	return n, Servers.Put(tx, n, &Server{Address: address})
}

// All are the records of t in rg.
func All[K comparable, V any](r *bolttable.ReadTx, t *bolttable.Table[K, V], rg bolttable.Range) (map[K]V, error) {
	out := map[K]V{}
	err := t.Scan(r, rg, func(k K, v *V) (bool, error) {
		out[k] = *v
		return true, nil
	})
	return out, err
}

// ReposOf are the repositories connection reads.
func ReposOf(r *bolttable.ReadTx, connection uint64) (map[RepoID]Repository, error) {
	out, err := All(r, Repositories, bolttable.Range{})
	maps.DeleteFunc(out, func(_ RepoID, repo Repository) bool { return repo.Connection != connection }) //nolint:gocritic // hugeParam: maps fixes it
	return out, err
}

// DropRepo deletes a repository with everything read from it.
func DropRepo(tx *bolttable.Tx, id RepoID) error {
	pulls := dropAll(tx, PullRequests, InRepo(id), func(k NumberID) string { return k.Name(PullName) })
	issues := dropAll(tx, OpenIssues, InRepo(id), func(k NumberID) string { return k.Name(IssueName) })
	flows := dropAll(tx, Workflows, InRepo(id), WorkflowID.Name)
	_, err := Repositories.Delete(tx, id)
	return errors.Join(pulls, issues, flows, err)
}

// Drop deletes an entry that is no more, and with it that somebody hid it.
func Drop[K, V any](tx *bolttable.Tx, t *bolttable.Table[K, V], id K, name string) error {
	_, err := t.Delete(tx, id)
	_, hidden := HiddenOnes.Delete(tx, name)
	return errors.Join(err, hidden)
}

func dropAll[K comparable, V any](tx *bolttable.Tx, t *bolttable.Table[K, V], rg bolttable.Range, name func(K) string) error {
	all, err := All(tx.Read(), t, rg)
	for k := range all {
		if err != nil {
			break
		}
		err = Drop(tx, t, k, name(k))
	}
	return err
}

// dropDays deletes the days that were counted with connection.
func dropDays(tx *bolttable.Tx, connection uint64) error {
	all, err := All(tx.Read(), Days, bolttable.Range{})
	for id, day := range all {
		if err != nil {
			break
		}
		if day.Connection == connection {
			_, err = Days.Delete(tx, id)
		}
	}
	return err
}

// DropConnection deletes a connection and what was read with it, the days
// counted with it included.
func DropConnection(tx *bolttable.Tx, id uint64) (found bool, err error) {
	repos, err := ReposOf(tx.Read(), id)
	if err != nil {
		return false, err
	}
	for repo := range repos {
		if err := DropRepo(tx, repo); err != nil {
			return false, err
		}
	}
	if err := dropDays(tx, id); err != nil {
		return false, err
	}
	for _, kind := range Kinds {
		if _, err := Readings.Delete(tx, ReadingID{Connection: id, Kind: kind}); err != nil {
			return false, err
		}
	}
	return Connections.Delete(tx, id)
}

// Purpose names what the key of the connection is sealed for: it opens for
// nothing else.
func (c *Connection) Purpose() sealed.Purpose {
	if c.App != 0 {
		return sealed.Purpose("forge-scout.app-key." + strconv.FormatInt(c.App, 10))
	}
	return sealed.Purpose(fmt.Sprintf("forge-scout.site-key.%d.%d", c.Server, c.Owner))
}

// Open opens the file at path. key opens what is sealed in it, and version is
// the app's.
func Open(ctx context.Context, path string, key *sealed.Sealer, version string, log *slog.Logger) (*bolttable.DB, error) {
	return bolttable.Open(ctx, path, schema, options(key, version, log))
}

// Restore puts the copy at from in the place of the file at path, while no
// program has it open. It needs no old key: key is the one the app has now.
func Restore(ctx context.Context, path, from string, key *sealed.Sealer, version string, log *slog.Logger) error {
	_, err := bolttable.Restore(ctx, path, from, schema, options(key, version, log))
	return err
}

func options(key *sealed.Sealer, version string, log *slog.Logger) bolttable.Options {
	return bolttable.Options{
		Name: "forge-scout", App: version, Logger: log, Key: bolttable.Key{ID: key.ID(), Has: key.Has},
		Copied:   func(_ context.Context, tx *bolttable.Tx) error { return eachKey(tx, key, opened) },
		Restored: func(_ context.Context, tx *bolttable.Tx) error { return eachKey(tx, key, closed) },
	}
}

// openMark stands before a key that lies open in a copy, so that a new machine
// can use the copy without the old key file. No sealed value begins like it.
const openMark = "open:"

func opened(key *sealed.Sealer, p sealed.Purpose, text string) (string, error) {
	plain, err := key.Open(p, text)
	return openMark + string(plain), err
}

// closed seals what lies open. Data from before an update is sealed already.
func closed(key *sealed.Sealer, p sealed.Purpose, text string) (string, error) {
	plain, open := strings.CutPrefix(text, openMark)
	if !open {
		return text, nil
	}
	return key.Seal(p, []byte(plain))
}

func eachKey(tx *bolttable.Tx, key *sealed.Sealer, change func(*sealed.Sealer, sealed.Purpose, string) (string, error)) error {
	all, err := All(tx.Read(), Connections, bolttable.Range{})
	for id := range all {
		if err != nil {
			break
		}
		conn := all[id]
		if conn.Key, err = change(key, conn.Purpose(), conn.Key); err == nil {
			err = Connections.Put(tx, id, &conn)
		}
	}
	return err
}
