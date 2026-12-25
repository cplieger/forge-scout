// Package reading brings what stands at the sites into the store: the pull
// requests of an account every few minutes, the runs of its workflows less
// often.
//
// A reading that was not whole deletes nothing, and one that began earlier
// never overwrites one that began later.
package reading

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/github"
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
	// oneByOne is how many pull requests a reading asks for by themselves,
	// because the list no longer names them. The next one asks for the rest.
	oneByOne = 50
)

// Problems are the open problems a reading can have, one for each connection.
var Problems = []problem.ProblemKind{
	{Code: github.CodeKeyRefused, Grave: true, Where: "sites.new_key", About: "GitHub refuses the App's key, so nothing of this account is read. Make a new key on the App's page at GitHub and give it to sites.new_key. If the App was deleted, remove the site and connect it again."},
	{Code: github.CodeNotInstalled, Grave: true, Where: "sites.list", About: "The App is made, but not installed on its account, so it reaches no repository. Open the install link of the site and choose the repositories."},
	{Code: github.CodeSuspended, Grave: true, About: "The App's owner suspended it at GitHub. They can end that on the App's page in the settings of the account."},
	{Code: github.CodeNotAllowed, About: "The App lacks a permission, so a part is not read. The site's entry in sites.list says which one; the account's owner agrees to it at GitHub."},
	{Code: github.CodeUnreachable, About: "GitHub does not answer. What is shown is as old as it says."},
}

// ofAccount are the problems of a whole account, of which it has one at a time.
var ofAccount = []string{github.CodeKeyRefused, github.CodeNotInstalled, github.CodeSuspended}

// Reader reads. Fields are set once, before the first reading.
type Reader struct {
	DB       *bolttable.DB
	Sealer   *sealed.Sealer
	Problems *problem.List
	Changed  func() // something that is shown may be different now
	Log      *slog.Logger
	// Site is how a site is reached; Options go with every request.
	Site    func(address string) forgeapi.Connection
	Options []forgeapi.Option

	mu      sync.Mutex
	clients map[uint64]opened
}

// opened is a client and the sealed key it was opened with: with another key
// in the store it is of no use any more.
type opened struct {
	*github.Client
	key string
}

// Key names what a stored App key is sealed for.
func Key(app int64) sealed.Purpose {
	return sealed.Purpose("forge-scout.app-key." + strconv.FormatInt(app, 10))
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
	for _, kind := range []string{store.Pulls, store.Runs} {
		r.Problems.Clear(github.CodeNotAllowed, account+"."+kind)
		r.Problems.Clear(github.CodeUnreachable, account+"."+kind)
	}
}

// client is the open client of a connection. It is kept, because it remembers
// what GitHub answered and how much may still be asked.
func (r *Reader) client(ctx context.Context, id uint64, conn *store.Connection) (*github.Client, error) {
	r.mu.Lock()
	was, open := r.clients[id]
	r.mu.Unlock()
	if open && was.key == conn.Key {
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
	key, err := r.Sealer.Open(Key(conn.App), conn.Key)
	if err != nil {
		return nil, fmt.Errorf("the stored key of %s: %w", conn.AppName, err)
	}
	c, err := github.Open(ctx, r.Site(server.Address), conn, masked.NewSecret(string(key)), r.Options...)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if was, open = r.clients[id]; open {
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

// Runs is the job that reads its workflows and their runs.
func (r *Reader) Runs(ctx context.Context, w *job.Run) error {
	return r.run(ctx, w, store.Runs, r.runs)
}

// pass is one reading of one connection.
type pass struct {
	began  time.Time
	client *github.Client
	run    *job.Run
	conn   store.Connection
	id     uint64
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
	if err == nil {
		return nil
	}
	return job.Fail(github.Code(err), err)
}

// note keeps how a reading went, and opens or ends the problem it showed.
func (r *Reader) note(ctx context.Context, p *pass, kind string, failed error) error {
	code := ""
	if failed != nil {
		code = github.Code(failed)
		r.Log.Warn("a reading was not whole", "account", p.conn.Account, "reading", kind, "code", code, "error", failed)
		if code == github.CodeKeyRefused || code == github.CodeNotInstalled || code == github.CodeSuspended {
			r.Forget(p.id) // look for the installation anew next time
		}
	}
	err := r.DB.Update(ctx, func(tx *bolttable.Tx) error {
		conn, found, err := store.Connections.Get(tx.Read(), p.id)
		if err != nil || !found {
			return err // and no problem of a site that is no more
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
		if failed := store.Connections.Put(tx, p.id, conn); failed != nil {
			return failed
		}
	}
	key := store.ReadingID{Connection: p.id, Kind: kind}
	reading, _, err := store.Readings.Get(tx.Read(), key)
	if err != nil {
		return err
	}
	reading.Tried, reading.Code = p.began, code
	if p.client != nil {
		reading.Lacks = p.client.Missing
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
		r.Problems.Clear(github.CodeUnreachable, part)
		if len(p.client.Missing) > 0 {
			r.Problems.Set(github.CodeNotAllowed, part, about)
		} else {
			r.Problems.Clear(github.CodeNotAllowed, part)
		}
	case github.CodeKeyRefused, github.CodeNotInstalled, github.CodeSuspended:
		for _, c := range ofAccount {
			if c != code {
				r.Problems.Clear(c, account)
			}
		}
		r.Problems.Set(code, account, about)
	case github.CodeNotAllowed, github.CodeUnreachable:
		r.Problems.Set(code, part, about)
	}
}

// save writes what a pass read, unless its connection was removed meanwhile.
func (r *Reader) save(ctx context.Context, p *pass, write func(tx *bolttable.Tx) error) error {
	return r.DB.Update(ctx, func(tx *bolttable.Tx) error {
		_, found, err := store.Connections.Get(tx.Read(), p.id)
		if err != nil || !found {
			return err
		}
		return write(tx)
	})
}
