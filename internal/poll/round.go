package poll

import (
	"context"
	"slices"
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

// Repositories reads what each owner has. One that no list holds any more goes
// when every list was read whole: a repository that moved between two owners
// stands in the other one's.
func (c *Connection) Repositories(ctx context.Context, told *Told) error {
	lists := c.Reader.Repositories(ctx, c.Owners)
	held, whole := map[int64]bool{}, true
	for i := range lists {
		l := &lists[i]
		whole = whole && l.Whole()
		for j := range l.Rows {
			held[l.Rows[j].ForgeID] = true
		}
		if err := c.Store.SaveRepositories(ctx, c.Site, c.ID, l.Of, l.Asked, l.Rows); err != nil {
			return err
		}
	}
	if whole {
		if err := c.Store.KeepRepositories(ctx, c.Site, c.ID, held); err != nil {
			return err
		}
	}
	for i := range lists {
		if err := c.read(ctx, told, keep.RepositoriesOf(lists[i].Of), lists[i].Asked, lists[i].Whole(), lists[i].Cut); err != nil {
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
	lists := c.lists(ctx, repos, time.Time{})
	known, err := c.Store.Known(ctx, c.ID)
	if err != nil {
		return err
	}
	leave := leaveArchived(repos, known, lists)
	reads, err := c.Store.Reads(ctx, c.ID)
	if err != nil {
		return err
	}
	compared := Compare(known, lists)
	quiet(compared.Write, known, lists, reads)
	if failed := c.save(ctx, told, known, compared.Write, leave); failed != nil {
		return failed
	}
	overlooked, err := c.ask(ctx, told, known, compared.Ask, outdated(known, lists, compared.Write), repos)
	if err != nil {
		return err
	}
	if err := c.readLists(ctx, told, lists, overlooked); err != nil {
		return err
	}
	return c.moveOn(ctx, lists)
}

// lists reads the open items, or with a time in since what changed of them.
func (c *Connection) lists(ctx context.Context, repos []forge.Repo, since time.Time) []sites.ItemList {
	lists := c.Reader.Items(ctx, c.Owners, since)
	if c.Reader.NeedsPullRequests() {
		lists = append(lists, c.Reader.InRepositories(ctx, forge.KindPullRequest, withPulls(repos, lists), since)...)
	}
	if since.IsZero() {
		return c.pastTheWindow(ctx, repos, lists)
	}
	return lists
}

// pastTheWindow reads the items of an owner who has more than the site's
// search answers repository by repository, in place of the owner's list.
func (c *Connection) pastTheWindow(ctx context.Context, repos []forge.Repo, lists []sites.ItemList) []sites.ItemList {
	var out []sites.ItemList
	for i := range lists {
		l := &lists[i]
		if !l.For.Owner || l.Repo != "" || l.Cut != sites.ResultWindow {
			out = append(out, *l)
			continue
		}
		if l.Kind == forge.KindPullRequest && c.Reader.NeedsPullRequests() {
			continue // read by repository already
		}
		theirs := slices.DeleteFunc(slices.Clone(repos), func(r forge.Repo) bool { return r.Archived || r.Owner != l.Of })
		out = append(out, c.Reader.InRepositories(ctx, l.Kind, theirs, time.Time{})...)
	}
	return out
}

// save writes what lists told, here and in known.
func (c *Connection) save(ctx context.Context, told *Told, known map[forge.Address]*forge.Held, write []forge.Held, leave []keep.Ended) error {
	if err := c.Store.SaveItems(ctx, c.Site, c.ID, write, leave); err != nil {
		return err
	}
	told.Wrote += len(write)
	told.Left += len(leave)
	for i := range write {
		known[write[i].Item.Address()] = &write[i]
	}
	for i := range leave {
		delete(known, leave[i].Address)
	}
	return nil
}

func (c *Connection) readLists(ctx context.Context, told *Told, lists []sites.ItemList, overlooked []forge.Item) error {
	for i := range lists {
		l := &lists[i]
		cut := l.Cut
		if l.Whole() && slices.ContainsFunc(overlooked, func(it forge.Item) bool { return tells(l, &it) }) {
			cut = cutOverlooked
		}
		if err := c.read(ctx, told, name(l), l.Asked, l.Whole(), cut); err != nil {
			return err
		}
	}
	return nil
}

// cutOverlooked is why a list read whole is none: the site's search lost an
// item that is open and belongs to it.
const cutOverlooked = "overlooked"

// ask asks for known items by their number, at most [maxAsked]: those missing
// from the lists that should hold them, and the outdated ones. It answers the
// missing ones that are open after all.
func (c *Connection) ask(ctx context.Context, told *Told, known map[forge.Address]*forge.Held, missing, outdated []forge.Address, repos []forge.Repo) ([]forge.Item, error) {
	byRef, lacks := map[string]forge.Repo{}, map[forge.Address]bool{}
	for i := range repos {
		byRef[repos[i].Ref] = repos[i]
	}
	for _, k := range missing {
		lacks[k] = true
	}
	for _, k := range outdated {
		if !lacks[k] {
			missing = append(missing, k)
		}
	}
	asks := make([]sites.ItemAsk, 0, min(len(missing), maxAsked))
	for _, k := range inAnyOrder(missing) {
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
		return nil, nil
	}
	told.Asked += len(asks)
	answers := slices.DeleteFunc(c.Reader.Ask(ctx, asks), func(a sites.Answer) bool {
		if a.Fate != sites.FateUnread {
			return false
		}
		told.cut("items by their number", a.Reason)
		// Only a missing item is in doubt, and only where the site was asked.
		return a.Reason == sites.HalfUsed || !lacks[forge.Address{Repo: a.Ask.Repo.Ref, Kind: a.Ask.Kind, Number: a.Ask.Number}]
	})
	settled := Settle(known, answers, func(ref string) bool { return byRef[ref].Ref != "" })
	told.Wrote += len(settled.Write)
	told.Left += len(settled.Leave)
	overlooked := slices.DeleteFunc(settled.Overlooked, func(it forge.Item) bool { return !lacks[it.Address()] })
	return overlooked, c.Store.SaveItems(ctx, c.Site, c.ID, settled.Write, settled.Leave)
}

func (c *Connection) read(ctx context.Context, told *Told, list string, asked time.Time, whole bool, cut string) error {
	if cut != "" {
		told.cut(list, cut)
	}
	return c.Store.SaveRead(ctx, c.ID, list, asked, whole, cut)
}
