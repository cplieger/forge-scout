package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forge-scout/internal/waiting"
	"github.com/cplieger/go/api"
)

type entryRef struct {
	ID string `path:"id" max:"1000"`
}

type hideAsk struct {
	entryRef
	Body HideAsk
}

// HideAsk is how an entry is hidden.
type HideAsk struct {
	ForGood bool `json:"for_good,omitempty"` // Whatever happens in it.
}

func (a *App) hide(ctx context.Context, in hideAsk) (api.None, error) {
	who := ""
	if by := api.Caller(ctx); by != nil {
		who = by.ID
	}
	return api.None{}, a.entry(ctx, func(tx *bolttable.Tx) error {
		all, err := waiting.All(tx.Read(), time.Now())
		if err != nil {
			return err
		}
		i := slices.IndexFunc(all, func(one waiting.Item) bool { return one.ID == in.ID }) //nolint:gocritic // hugeParam: slices fixes it
		if i < 0 {
			return api.Refuse(noEntry, "")
		}
		return store.HiddenOnes.Put(tx, in.ID, all[i].Hide(who, time.Now(), in.Body.ForGood))
	})
}

func (a *App) show(ctx context.Context, in entryRef) (api.None, error) {
	return api.None{}, a.entry(ctx, func(tx *bolttable.Tx) error {
		was, err := store.HiddenOnes.Delete(tx, in.ID)
		if err == nil && !was {
			err = api.Refuse(noEntry, "")
		}
		return err
	})
}

func (a *App) entry(ctx context.Context, save func(tx *bolttable.Tx) error) error {
	err := a.Reader.DB.Update(ctx, save)
	if err == nil {
		a.Waiting.Changed()
	}
	return err
}

// saveSite keeps for whom a site is read and what is left out of it. What is
// left out goes from the list at once, what is taken in comes with the next
// reading.
func (a *App) saveSite(ctx context.Context, in siteEdit) error {
	err := a.Reader.DB.Update(ctx, func(tx *bolttable.Tx) error {
		conn, found, err := store.Connections.Get(tx.Read(), in.ID)
		if err != nil {
			return err
		}
		if !found {
			return api.Refuse(noSite, "")
		}
		conn.You = in.Body.You
		if in.Body.LeaveOut != nil {
			if err := leaveOut(tx, in.ID, &conn, *in.Body.LeaveOut); err != nil {
				return err
			}
		}
		return store.Connections.Put(tx, in.ID, &conn)
	})
	if err != nil {
		return err
	}
	a.Sites.Changed()
	a.Waiting.Changed()
	if in.Body.LeaveOut != nil {
		a.read(ctx, in.ID)
	}
	return nil
}

// leaveOut makes names the repositories conn leaves out, and deletes what was
// read of them. A name must be one it reads or leaves out already.
func leaveOut(tx *bolttable.Tx, id uint64, conn *store.Connection, names []string) error {
	type one struct {
		path string
		id   int64
	}
	known := map[string]one{}
	repos, err := store.ReposOf(tx.Read(), id)
	if err != nil {
		return err
	}
	for repo, path := range conn.LeftOut {
		known[strings.ToLower(path)] = one{path, repo}
	}
	for repo := range repos {
		known[strings.ToLower(repos[repo].Path)] = one{repos[repo].Path, repo.Repo}
	}
	conn.LeftOut = map[int64]string{}
	for _, name := range names {
		repo, ok := known[strings.ToLower(name)]
		if !ok {
			return api.Faulty("leave_out", "not_allowed", name)
		}
		conn.LeftOut[repo.id] = repo.path
		if err := store.DropRepo(tx, store.RepoID{Server: conn.Server, Repo: repo.id}); err != nil {
			return err
		}
	}
	return nil
}
