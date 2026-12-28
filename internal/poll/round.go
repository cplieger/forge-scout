package poll

import (
	"context"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
)

// maxAsked is how many missing items one round asks for.
const maxAsked = 50

// Connection is one connection to a site and where its rows stand.
type Connection struct {
	Reader *sites.Reader
	Store  *keep.Store
	// Workflows is nil where the site has no workflow definitions.
	Workflows WorkflowSource
	// Owners are those whose items are all the person's.
	Owners []string
	Site   int64
	ID     int64
}

// Told is what one round changed.
type Told struct {
	// Cut names each list that was not read whole, and why.
	Cut   map[string]string
	Wrote int
	Left  int
	Asked int
	// Runs is how many runs were new or told something new, RunsAsked how
	// many were asked for by their number.
	Runs      int64
	RunsAsked int
}

func (t *Told) cut(list, why string) {
	if t.Cut == nil {
		t.Cut = map[string]string{}
	}
	t.Cut[list] = why
}

// Repositories reads what each owner has.
func (c *Connection) Repositories(ctx context.Context, told *Told) error {
	for _, l := range c.Reader.Repositories(ctx, c.Owners) {
		if err := c.Store.SaveRepositories(ctx, c.Site, c.ID, l.Of, l.Asked, l.Whole(), l.Rows); err != nil {
			return err
		}
		if err := c.read(ctx, told, keep.RepositoriesOf(l.Of), l.Asked, l.Cut); err != nil {
			return err
		}
	}
	return nil
}

// Items reads the open items and saves what changed, then asks for those that
// no list holds any more.
func (c *Connection) Items(ctx context.Context, told *Told) error {
	repos, err := c.Store.Repositories(ctx, c.ID)
	if err != nil {
		return err
	}
	lists := c.Reader.Items(ctx, c.Owners)
	if c.Reader.NeedsPullRequests() {
		lists = append(lists, c.Reader.PullRequests(ctx, withPulls(repos, lists))...)
	}
	known, err := c.Store.Known(ctx, c.ID)
	if err != nil {
		return err
	}
	// The site refuses every action in an archived repository, so its items
	// are nobody's work.
	closed := archived(repos)
	var leave []forge.Address
	for k := range known {
		if closed[k.Repo] {
			leave = append(leave, k)
			delete(known, k)
		}
	}
	for i := range lists {
		lists[i].Rows = without(lists[i].Rows, closed)
	}
	reads, err := c.Store.Reads(ctx, c.ID)
	if err != nil {
		return err
	}
	compared := Compare(known, lists)
	quiet(compared.Write, known, lists, reads)
	if err := c.Store.SaveItems(ctx, c.Site, c.ID, compared.Write, leave); err != nil {
		return err
	}
	told.Wrote += len(compared.Write)
	told.Left += len(leave)
	for i := range lists {
		if err := c.read(ctx, told, name(&lists[i]), lists[i].Asked, lists[i].Cut); err != nil {
			return err
		}
	}
	return c.ask(ctx, told, known, compared.Ask, repos)
}

func (c *Connection) ask(ctx context.Context, told *Told, known map[forge.Address]*forge.Held, missing []forge.Address, repos []forge.Repo) error {
	byRef := map[string]forge.Repo{}
	for i := range repos {
		byRef[repos[i].Ref] = repos[i]
	}
	asks := make([]sites.ItemAsk, 0, min(len(missing), maxAsked))
	for _, k := range inTurn(missing, known) {
		if len(asks) == maxAsked {
			break
		}
		repo, ok := byRef[k.Repo]
		if !ok {
			repo = forge.Repo{Ref: k.Repo, Path: known[k].Item.Repo}
		}
		asks = append(asks, sites.ItemAsk{Kind: k.Kind, Repo: repo, Number: k.Number})
	}
	if len(asks) == 0 {
		return nil
	}
	settled := Settle(known, c.Reader.Ask(ctx, asks))
	told.Asked += len(asks)
	told.Wrote += len(settled.Write)
	told.Left += len(settled.Leave)
	return c.Store.SaveItems(ctx, c.Site, c.ID, settled.Write, settled.Leave)
}

func (c *Connection) read(ctx context.Context, told *Told, list string, asked time.Time, cut string) error {
	if cut != "" {
		told.cut(list, cut)
	}
	return c.Store.SaveRead(ctx, c.ID, list, asked, cut)
}
