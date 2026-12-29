package poll

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
)

// lag is how much of what was told is asked for again: a site's search lists
// some changes late.
const lag = 5 * time.Minute

// Changes reads only what changed on the lists since each was last read, and
// one that was never read whole as it is. An item that left a list for another
// reason than its end is found by the next [Connection.Items], which this one
// falls back to where no list ever was read whole.
func (c *Connection) Changes(ctx context.Context, told *Told) error {
	reads, err := c.Store.Reads(ctx, c.ID)
	if err != nil {
		return err
	}
	since := func(l *sites.ItemList) time.Time { return reads[name(l)].Since }
	if !slices.ContainsFunc(slices.Collect(maps.Values(reads)), func(r keep.Read) bool { return !r.Since.IsZero() }) {
		return c.Items(ctx, told)
	}
	repos, err := c.Store.Repositories(ctx, c.ID)
	if err != nil {
		return err
	}
	lists := c.lists(ctx, repos, since)
	known, err := c.Store.Known(ctx, c.ID)
	if err != nil {
		return err
	}
	leave := leaveUnread(repos, known, lists)
	ended, unclear := endings(known, lists)
	ours := c.ours(repos, reads)
	compared := Compare(known, lists, ours)
	quiet(compared.Write, known, lists, reads)
	if err := c.save(ctx, told, known, compared.Write, append(leave, ended...)); err != nil {
		return err
	}
	for i := range lists {
		if lists[i].Whole() {
			told.Whole++
		} else {
			told.cut("changes "+name(&lists[i]), lists[i].Cut)
		}
	}
	if _, err := c.ask(ctx, told, known, nil, append(unclear, c.outdated(known, lists, compared.Write)...), repos, ours); err != nil {
		return err
	}
	return c.moveOn(ctx, lists)
}

// endings are the known items that lists of changes told of as ended. One that
// another list, or another page, told of as open is unclear: it is taken out of
// the lists.
func endings(known map[forge.Address]*forge.Held, lists []sites.ItemList) (ended []keep.Ended, unclear []forge.Address) {
	at := map[forge.Address]time.Time{}
	for i := range lists {
		for _, k := range lists[i].Ended {
			if lists[i].Asked.After(at[k]) {
				at[k] = lists[i].Asked
			}
		}
	}
	seen, _ := together(lists)
	for k, asked := range at {
		switch {
		case known[k] == nil:
		case seen[k] != nil:
			unclear = append(unclear, k)
		case !asked.Before(known[k].Asked):
			ended = append(ended, keep.Ended{Address: k, Asked: asked, Closed: true})
		}
	}
	for i := range lists {
		lists[i].Rows = dropItems(lists[i].Rows, func(it *forge.Item) bool { _, ok := at[it.Address()]; return ok })
	}
	return ended, unclear
}

// outdated are the known pull requests whose checks no list told now although
// they changed, or although their checks had not ended: a check that ends is no
// change to a site. Where the long lists tell no checks, those are among them
// that no question by their number has answered yet.
func (c *Connection) outdated(known map[forge.Address]*forge.Held, lists []sites.ItemList, wrote []forge.Held) (out []forge.Address) {
	told, changed := map[forge.Address]bool{}, map[forge.Address]bool{}
	for i := range lists {
		for j := range lists[i].Rows {
			if it := &lists[i].Rows[j]; it.Checks != forge.VerdictUnknown {
				told[it.Address()] = true
			}
		}
	}
	for i := range wrote {
		changed[wrote[i].Item.Address()] = true
	}
	thin := c.Reader.NeedsPullRequests()
	for k, h := range known {
		if k.Kind == forge.KindPullRequest && !told[k] && (changed[k] || h.Item.Checks == forge.VerdictPending || thin && h.Item.Checks == forge.VerdictUnknown) {
			out = append(out, k)
		}
	}
	return out
}

// moveOn sets from when each list that was read whole is next asked for its
// changes: the newest one the site told of, by its own clock, less [lag]. Some
// accounts can date an update into the future, which would hide all others
// until then.
func (c *Connection) moveOn(ctx context.Context, lists []sites.ItemList) error {
	since := map[string]time.Time{}
	for i := range lists {
		l := &lists[i]
		at := l.Newest
		if at.After(l.Asked) {
			at = l.Asked
		}
		if l.Whole() && !at.IsZero() {
			since[name(l)] = at.Add(-lag)
		}
	}
	return c.Store.SaveSince(ctx, c.ID, since)
}
