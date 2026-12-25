// Package reading brings what stands at the sites into the store: the pull
// requests and issues of an account every few minutes, the runs of its workflows
// less often.
//
// A reading that was not whole deletes nothing, and one that began earlier
// never overwrites one that began later.
package reading

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/process/job"
	"github.com/cplieger/go/process/problem"
)

const (
	// atOnce is how many repositories are read beside each other.
	atOnce = 4
	// oneByOne is how many pull requests or issues a reading asks for by
	// themselves, because the list no longer names them. The next one asks for the rest.
	oneByOne = 50
)

// Problems are the open problems a reading can have, one for each connection.
var Problems = []problem.ProblemKind{
	{Code: sites.CodeKeyRefused, Grave: true, Where: "sites.new_key", About: "The site refuses the key, so nothing of it is read. Make a new one, for a GitHub App on the App's page, else where the site keeps your access tokens, and give it to sites.new_key. If the App was deleted, remove the site and connect it again."},
	{Code: sites.CodeNotInstalled, Grave: true, Where: "sites.list", About: "The App is made, but not installed on its account, so it reaches no repository. Open the install link of the site and choose the repositories."},
	{Code: sites.CodeSuspended, Grave: true, About: "The App's owner suspended it at GitHub. They can end that on the App's page in the settings of the account."},
	{Code: sites.CodeNotAllowed, About: "The key or the App lacks a permission, so a part is not read. The list names that part in missing_sources; sites.list names what an App lacks."},
	{Code: sites.CodeUnreachable, About: "The site does not answer. What is shown is as old as it says."},
}

// ofAccount are the problems of a whole account, of which it has one at a time.
var ofAccount = []string{sites.CodeKeyRefused, sites.CodeNotInstalled, sites.CodeSuspended}

// Reader reads. Fields are set once, before the first reading.
type Reader struct {
	DB       *bolttable.DB
	Sealer   *sealed.Sealer
	Problems *problem.List
	Changed  func() // something that is shown may be different now
	Log      *slog.Logger
	// Site is how the site at an address is reached.
	Site func(address string) (forgeapi.Connection, []forgeapi.Option)

	mu      sync.Mutex
	clients map[uint64]opened
}

// opened is a client and the sealed key it was opened with: with another key
// in the store it is of no use any more.
type opened struct {
	*sites.Client
	key string
}

// Purpose names what the key of conn is sealed for: it opens for nothing else.
func Purpose(conn *store.Connection) sealed.Purpose {
	if conn.App != 0 {
		return sealed.Purpose("forge-scout.app-key." + strconv.FormatInt(conn.App, 10))
	}
	return sealed.Purpose(fmt.Sprintf("forge-scout.site-key.%d.%d", conn.Server, conn.Owner))
}

// Forget lets go of what is remembered about a connection, because it was
// removed or has another key.
func (r *Reader) Forget(connection uint64) {
	r.mu.Lock()
	c, open := r.clients[connection]
	delete(r.clients, connection)
	r.mu.Unlock()
	if open {
		c.Close()
	}
}

// Removed forgets a connection that is no more, with its problems.
func (r *Reader) Removed(connection uint64) {
	r.Forget(connection)
	account := strconv.FormatUint(connection, 10)
	for _, c := range ofAccount {
		r.Problems.Clear(c, account)
	}
	for _, kind := range store.Kinds {
		r.Problems.Clear(sites.CodeNotAllowed, account+"."+kind)
		r.Problems.Clear(sites.CodeUnreachable, account+"."+kind)
	}
}

// client is the open client of a connection. It is kept, because it remembers
// what GitHub answered and how much may still be asked.
func (r *Reader) client(ctx context.Context, id uint64, conn *store.Connection) (*sites.Client, error) {
	r.mu.Lock()
	was, known := r.clients[id]
	r.mu.Unlock()
	if known && was.key == conn.Key {
		return was.Client, nil
	}
	var server store.Server
	err := r.DB.View(ctx, func(tx *bolttable.ReadTx) (err error) {
		server, _, err = store.Servers.Get(tx, conn.Server)
		return err
	})
	if err != nil {
		return nil, err
	}
	key, err := r.Sealer.Open(Purpose(conn), conn.Key)
	if err != nil {
		return nil, fmt.Errorf("the stored key of %s: %w", conn.Account, err)
	}
	open := sites.OpenKey
	if conn.App != 0 {
		open = sites.Open
	}
	site, opts := r.Site(server.Address)
	c, err := open(ctx, site, conn, masked.NewSecret(string(key)), opts...)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if was, known = r.clients[id]; known {
		if was.key == conn.Key { // the other reading was quicker
			c.Close()
			return was.Client, nil
		}
		was.Close()
	}
	if r.clients == nil {
		r.clients = map[uint64]opened{}
	}
	r.clients[id] = opened{Client: c, key: conn.Key}
	return c, nil
}

// Targets are the connections, as the jobs name them.
func (r *Reader) Targets() []string {
	var out []string
	err := r.DB.View(context.Background(), func(tx *bolttable.ReadTx) error {
		return store.Connections.Scan(tx, bolttable.Range{}, func(id uint64, _ *store.Connection) (bool, error) {
			out = append(out, strconv.FormatUint(id, 10))
			return true, nil
		})
	})
	if err != nil {
		r.Log.Error("the connections cannot be read", "error", err)
	}
	return out
}

// Pulls is the job that reads the pull requests of the connection it is
// started for.
func (r *Reader) Pulls(ctx context.Context, w *job.Run) error {
	return r.run(ctx, w, store.Pulls, r.pulls)
}

// Issues is the job that reads its issues.
func (r *Reader) Issues(ctx context.Context, w *job.Run) error {
	return r.run(ctx, w, store.Issues, r.issues)
}

// Runs is the job that reads its workflows and their runs.
func (r *Reader) Runs(ctx context.Context, w *job.Run) error {
	return r.run(ctx, w, store.Runs, r.runs)
}

// pass is one reading of one connection.
type pass struct {
	accounts []string // that could not be read
	lacks    []string // what the key may not see
	began    time.Time
	client   *sites.Client
	run      *job.Run
	conn     store.Connection
	id       uint64
}

func (r *Reader) run(ctx context.Context, w *job.Run, kind string, read func(context.Context, *pass) error) error {
	id, err := strconv.ParseUint(w.Job().Target, 10, 64)
	if err != nil {
		return fmt.Errorf("no connection %q", w.Job().Target)
	}
	p := &pass{id: id, run: w, began: time.Now()}
	found := false
	err = r.DB.View(ctx, func(tx *bolttable.ReadTx) (err error) {
		p.conn, found, err = store.Connections.Get(tx, id)
		return err
	})
	if err != nil || !found {
		return err // removed a moment ago
	}
	if p.client, err = r.client(ctx, id, &p.conn); err == nil {
		err = read(ctx, p)
	}
	if ended := ctx.Err(); ended != nil {
		if !errors.Is(ended, context.DeadlineExceeded) {
			return ended // the app stops, or somebody cancelled: that says nothing about the site
		}
		err, ctx = ended, context.WithoutCancel(ctx)
	}
	return errors.Join(r.note(ctx, p, kind, err), jobError(err))
}

func jobError(err error) error {
	if err == nil || sites.NotOffered(err) {
		return nil
	}
	return job.Fail(sites.Code(err), err)
}

// note keeps how a reading went, and opens or ends the problem it showed.
func (r *Reader) note(ctx context.Context, p *pass, kind string, failed error) error {
	code := ""
	if failed != nil {
		code = sites.Code(failed)
		level := slog.LevelWarn
		if sites.NotOffered(failed) {
			level = slog.LevelDebug // it says so every time
		}
		r.Log.Log(ctx, level, "a reading was not whole", "account", p.conn.Account, "reading", kind, "code", code, "error", failed)
		if code == sites.CodeKeyRefused || code == sites.CodeNotInstalled || code == sites.CodeSuspended {
			r.Forget(p.id) // look for the installation anew next time
		}
	}
	err := r.DB.Update(ctx, func(tx *bolttable.Tx) error {
		conn, found, err := store.Connections.Get(tx.Read(), p.id)
		if err != nil || !found || conn.Key != p.conn.Key {
			return err // and no problem of a site that is no more, or of an old key
		}
		r.show(p, kind, code)
		return noteIn(tx, p, &conn, kind, code)
	})
	r.Changed()
	return err
}

func noteIn(tx *bolttable.Tx, p *pass, conn *store.Connection, kind, code string) error {
	if code == "" && conn.Account != p.client.Login { // it was renamed
		conn.Account = p.client.Login
		// The new name can be read by another connection already; then the old
		// one stays here.
		if failed := store.Connections.Put(tx, p.id, conn); failed != nil && !errors.Is(failed, bolttable.ErrConflict) {
			return failed
		}
	}
	key := store.ReadingID{Connection: p.id, Kind: kind}
	reading, _, err := store.Readings.Get(tx.Read(), key)
	if err != nil {
		return err
	}
	reading.Tried, reading.Code = p.began, code
	reading.Accounts = p.accounts
	if p.client != nil {
		reading.Lacks = slices.Concat(p.client.Missing, p.lacks)
	}
	if code == "" {
		reading.Whole = p.began
	}
	return store.Readings.Put(tx, key, &reading)
}

// show opens the problem a reading ended with, and ends those it proves over.
// A reading that only had to wait proves nothing.
func (r *Reader) show(p *pass, kind, code string) {
	account := strconv.FormatUint(p.id, 10)
	part := account + "." + kind
	about := map[string]string{"account": p.conn.Account}
	switch code {
	case "":
		for _, c := range ofAccount {
			r.Problems.Clear(c, account)
		}
		r.Problems.Clear(sites.CodeUnreachable, part)
		if len(p.client.Missing)+len(p.lacks) > 0 {
			r.Problems.Set(sites.CodeNotAllowed, part, about)
		} else {
			r.Problems.Clear(sites.CodeNotAllowed, part)
		}
	case sites.CodeKeyRefused, sites.CodeNotInstalled, sites.CodeSuspended:
		for _, c := range ofAccount {
			if c != code {
				r.Problems.Clear(c, account)
			}
		}
		r.Problems.Set(code, account, about)
	case sites.CodeNotAllowed, sites.CodeUnreachable:
		r.Problems.Set(code, part, about)
	}
}

// save writes what a pass read, unless its connection was removed meanwhile or
// has another key: then the next pass says what holds.
func (r *Reader) save(ctx context.Context, p *pass, write func(tx *bolttable.Tx) error) error {
	return r.DB.Update(ctx, func(tx *bolttable.Tx) error {
		conn, found, err := store.Connections.Get(tx.Read(), p.id)
		if err != nil || !found || conn.Key != p.conn.Key {
			return err
		}
		return write(tx)
	})
}
