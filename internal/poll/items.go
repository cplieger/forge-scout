// Package poll turns what a reading brought into what the app holds. What
// changed, what left and what has to be asked for is decided here, by pure
// functions over "known" and "read"; the reading itself and the store are
// other packages'.
package poll

import (
	"cmp"
	"reflect"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/sites"
)

// Compared is what a round's lists say about the items a connection knows.
type Compared struct {
	// Write are the items that are new or changed.
	Write []forge.Held
	// Ask are the known ones that no list holds any more although each list
	// that held them was read whole: only the site can say what became of
	// them.
	Ask []forge.Address
}

// Compare holds lists against known. A list that was cut takes nothing away,
// what is not known never replaces what is, and an answer to an older request
// never replaces a newer one's. ours reports an item whose repository can still
// stand in an owner's list: one of another repository is kept for no owner.
func Compare(known map[forge.Address]*forge.Held, lists []sites.ItemList, ours func(it *forge.Item) bool) Compared {
	seen, order := together(lists)
	var out Compared
	for _, k := range order {
		now := seen[k]
		if was := known[k]; was != nil {
			if now.Asked.Before(was.Asked) {
				continue
			}
			told := now.Item.Why
			Fill(&now.Item, &was.Item)
			now.Item.Why = told.Or(untold(&was.Item, now.Item.Updated, lists, ours))
			if was.Lost.IsZero() && same(&now.Item, &was.Item) {
				continue
			}
		}
		out.Write = append(out.Write, *now)
	}
	for k, was := range known {
		if seen[k] == nil && untold(&was.Item, was.Item.Updated, lists, ours).None() {
			out.Ask = append(out.Ask, k)
		}
	}
	slices.SortFunc(out.Ask, func(a, b forge.Address) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Number, b.Number))
	})
	return out
}

// together is every item of lists once, in their order: the newest answer
// about it, what that lacks taken from the others, kept for everything any of
// them keeps it for.
func together(lists []sites.ItemList) (map[forge.Address]*forge.Held, []forge.Address) {
	seen := map[forge.Address]*forge.Held{}
	var order []forge.Address
	for i := range lists {
		l := &lists[i]
		for j := range l.Rows {
			now := &forge.Held{Item: l.Rows[j], Asked: l.Asked}
			k := now.Item.Address()
			was := seen[k]
			switch {
			case was == nil:
				order = append(order, k)
			case was.Asked.After(now.Asked):
				now, was = was, now
				fallthrough
			default:
				why := now.Item.Why.Or(was.Item.Why)
				Fill(&now.Item, &was.Item)
				now.Item.Why = why
			}
			seen[k] = now
		}
	}
	return seen, order
}

// untold is the part of what keeps it that no whole list answers for: its list
// was cut, was not read this time, or holds only what changed since it was
// updated.
func untold(it *forge.Item, updated time.Time, lists []sites.ItemList, ours func(it *forge.Item) bool) forge.Why {
	told := forge.Why{Owner: !ours(it)}
	for i := range lists {
		if l := &lists[i]; l.Whole() && !updated.Before(l.Since) && covers(l, it) {
			told = told.Or(l.For)
		}
	}
	return it.Why.Without(told)
}

// covers reports a list of the items of it's kind, owner and repository.
func covers(l *sites.ItemList, it *forge.Item) bool {
	return l.Kind == it.Kind && (!l.For.Owner || l.Of == it.Owner) && (l.Repo == "" || l.Repo == it.RepoRef)
}

// tells reports a list that has to hold it, for what keeps it.
func tells(l *sites.ItemList, it *forge.Item) bool {
	return covers(l, it) && it.Why.Without(l.For) != it.Why
}

// Fill gives now what it does not tell and was, an earlier answer about the
// same item, does: checks, reviews and merge state only where both are of one
// commit. What keeps the item is the caller's to say.
func Fill(now, was *forge.Item) {
	keep := func(k *forge.Known, was forge.Known) {
		if *k == forge.NotKnown {
			*k = was
		}
	}
	keep(&now.Robot, was.Robot)
	now.RepoID = cmp.Or(now.RepoID, was.RepoID)
	now.Owner = cmp.Or(now.Owner, was.Owner)
	now.LastWord = cmp.Or(now.LastWord, was.LastWord)
	now.Head = cmp.Or(now.Head, was.Head)
	if now.Head != was.Head {
		return
	}
	now.Checks = cmp.Or(now.Checks, was.Checks)
	keep(&now.Mergeable, was.Mergeable)
	keep(&now.ChangesRequested, was.ChangesRequested)
	keep(&now.ByQueue, was.ByQueue)
	keep(&now.Queued, was.Queued)
}

// same reports two answers that tell the same. Times are compared as moments.
func same(a, b *forge.Item) bool {
	x, y := *a, *b
	words := func(i *forge.Item) forge.Word {
		if i.LastWord == nil {
			return forge.Word{By: "\x00"}
		}
		return *i.LastWord
	}
	v, w := words(&x), words(&y)
	if !slices.Equal(x.Labels, y.Labels) || !x.Created.Equal(y.Created) || !x.Updated.Equal(y.Updated) || v.By != w.By || !v.At.Equal(w.At) {
		return false
	}
	x.Labels, x.LastWord, x.Created, x.Updated = y.Labels, y.LastWord, y.Created, y.Updated
	return reflect.DeepEqual(x, y)
}
