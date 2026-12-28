package poll

import (
	"context"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
)

// lag is how much of what was told is asked for again: a site's search lists
// some changes late.
const lag = 5 * time.Minute

// Changes reads only what changed on the lists since the last look. An item
// that left a list for another reason than its end is found by the next
// [Connection.Items], which this one falls back to before the first.
func (c *Connection) Changes(ctx context.Context, told *Told) error {
	reads, err := c.Store.Reads(ctx, c.ID)
	if err != nil {
		return err
	}
	since := reads[keep.Changes].Since
	if since.IsZero() {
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
	leave := leaveArchived(repos, known, lists)
	ended, unclear := endings(known, lists)
	compared := Compare(known, lists)
	quiet(compared.Write, known, lists, reads)
	if err := c.save(ctx, told, known, compared.Write, append(leave, ended...)); err != nil {
		return err
	}
	for i := range lists {
		if lists[i].Cut != "" {
			told.cut("changes "+name(&lists[i]), lists[i].Cut)
		}
	}
	if _, err := c.ask(ctx, told, known, nil, append(unclear, outdated(known, lists, compared.Write)...), repos); err != nil {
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
			ended = append(ended, keep.Ended{Address: k, Asked: asked})
		}
	}
	for i := range lists {
		lists[i].Rows = dropItems(lists[i].Rows, func(it *forge.Item) bool { _, ok := at[it.Address()]; return ok })
	}
	return ended, unclear
}

// outdated are the known pull requests whose checks no list told now although
// they changed, or although their checks had not ended: a check that ends is no
// change to a site.
func outdated(known map[forge.Address]*forge.Held, lists []sites.ItemList, wrote []forge.Held) (out []forge.Address) {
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
	for k, h := range known {
		if k.Kind == forge.KindPullRequest && !told[k] && (changed[k] || h.Item.Checks == forge.VerdictPending) {
			out = append(out, k)
		}
	}
	return out
}

// moveOn sets from when the next look asks for changes, once every list was
// read whole: the newest change the site told of, by its own clock, less [lag].
// Some accounts can date an update into the future, which would hide all others
// until then.
func (c *Connection) moveOn(ctx context.Context, lists []sites.ItemList) error {
	var newest, asked time.Time
	for i := range lists {
		if !lists[i].Whole() {
			return nil
		}
		at := lists[i].Newest
		if at.After(lists[i].Asked) {
			at = lists[i].Asked
		}
		if at.After(newest) {
			newest, asked = at, lists[i].Asked
		}
	}
	if newest.IsZero() {
		return nil
	}
	return c.Store.SaveSince(ctx, c.ID, asked, newest.Add(-lag))
}
