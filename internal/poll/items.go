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

// Key is an item's address on its site. The repository stands by the way the
// library addresses it, since not every list tells its number.
type Key struct {
	Repo   string
	Kind   forge.Kind
	Number int
}

// KeyOf is it's.
func KeyOf(it *forge.Item) Key { return Key{Repo: it.RepoRef, Kind: it.Kind, Number: it.Number} }

// Held is an item as one connection knows it. Item.Why is what keeps it for
// this connection.
type Held struct {
	// Asked is when the request was sent whose answer the item is.
	Asked time.Time
	Item  forge.Item
}

// Compared is what a round's lists say about the items a connection knows.
type Compared struct {
	// Write are the items that are new or changed.
	Write []Held
	// Ask are the known ones that no list holds any more although each list
	// that held them was read whole: only the site can say what became of
	// them.
	Ask []Key
}

// Compare holds lists against known. A list that was cut takes nothing away,
// what is not known never replaces what is, and an answer to an older request
// never replaces a newer one's.
func Compare(known map[Key]Held, lists []sites.ItemList) Compared {
	seen := map[Key]*Held{}
	var order []Key
	for i := range lists {
		l := &lists[i]
		for j := range l.Rows {
			it := &l.Rows[j]
			k := KeyOf(it)
			at, ok := seen[k]
			switch {
			case !ok:
				seen[k] = &Held{Item: *it, Asked: l.Asked}
				order = append(order, k)
			default:
				why := at.Item.Why.Or(it.Why)
				if l.Asked.After(at.Asked) {
					*at = Held{Item: Over(*it, &at.Item), Asked: l.Asked}
				} else {
					at.Item = Over(at.Item, it)
				}
				at.Item.Why = why
			}
		}
	}
	var out Compared
	for _, k := range order {
		now := *seen[k]
		was, ok := known[k]
		if ok {
			if now.Asked.Before(was.Asked) {
				continue
			}
			now.Item = Over(now.Item, &was.Item)
			now.Item.Why = now.Item.Why.Or(untold(&was.Item, lists))
			if same(&now.Item, &was.Item) {
				continue
			}
		}
		out.Write = append(out.Write, now)
	}
	for k, was := range known {
		if seen[k] == nil && untold(&was.Item, lists).None() {
			out.Ask = append(out.Ask, k)
		}
	}
	slices.SortFunc(out.Ask, func(a, b Key) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Number, b.Number))
	})
	return out
}

// untold is the part of what keeps it that no whole list answers for: its list was cut,
// or was not read this time.
func untold(it *forge.Item, lists []sites.ItemList) forge.Why {
	told := forge.Why{}
	for i := range lists {
		l := &lists[i]
		if l.Kind != it.Kind || !l.Whole() || l.For.Owner && l.Of != it.Owner || l.Repo != "" && l.Repo != it.RepoRef {
			continue
		}
		told = told.Or(l.For)
	}
	return it.Why.Without(told)
}

// Over is now with what it does not tell taken from was, an earlier answer
// about the same item: checks, reviews and merge state only where both are of
// one commit.
func Over(now forge.Item, was *forge.Item) forge.Item {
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
		return now
	}
	now.Checks = cmp.Or(now.Checks, was.Checks)
	keep(&now.Mergeable, was.Mergeable)
	keep(&now.ChangesRequested, was.ChangesRequested)
	keep(&now.Queued, was.Queued)
	return now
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
