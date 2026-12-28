package poll

import (
	"math/rand/v2"
	"slices"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
)

// name is how a list is called where its reading is kept.
func name(l *sites.ItemList) string {
	switch {
	case l.Repo != "":
		return keep.RepositorysList(l.Kind, l.Repo)
	case l.For.Owner:
		return keep.OwnersList(l.Kind, l.Of)
	case l.For.Opened:
		return string(l.Kind) + " opened"
	case l.For.Assigned:
		return string(l.Kind) + " assigned"
	}
	return string(l.Kind) + " review"
}

// quiet marks those of write that are new and stand only in lists that were
// never read whole before. A list of one owner stands for its repositories.
func quiet(write []forge.Held, known map[forge.Address]*forge.Held, lists []sites.ItemList, reads map[string]keep.Read) {
	news := map[forge.Address]bool{}
	for i := range lists {
		before := !reads[name(&lists[i])].FirstWhole.IsZero()
		for j := range lists[i].Rows {
			it := &lists[i].Rows[j]
			if before || lists[i].For.Owner && !reads[keep.RepositorysList(it.Kind, it.RepoRef)].FirstWhole.IsZero() {
				news[it.Address()] = true
			}
		}
	}
	for i := range write {
		k := write[i].Item.Address()
		write[i].Quiet = known[k] == nil && !news[k]
	}
}

// withPulls are the repositories an owner's list names a pull request of, or
// all of an owner's whose list was cut.
func withPulls(repos []forge.Repo, lists []sites.ItemList) []forge.Repo {
	with, cut := map[string]bool{}, map[string]bool{}
	for i := range lists {
		l := &lists[i]
		if l.Kind != forge.KindPullRequest || !l.For.Owner {
			continue
		}
		cut[l.Of] = cut[l.Of] || !l.Whole()
		for j := range l.Rows {
			with[l.Rows[j].RepoRef] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(repos), func(r forge.Repo) bool { return r.Archived || !with[r.Ref] && !cut[r.Owner] })
}

// leaveArchived takes the items of archived repositories out of known and
// lists, and answers the known ones: the site refuses every action there, so
// they are nobody's work.
func leaveArchived(repos []forge.Repo, known map[forge.Address]*forge.Held, lists []sites.ItemList) (leave []keep.Ended) {
	closed := archived(repos)
	for k, h := range known {
		if closed[k.Repo] {
			leave = append(leave, keep.Ended{Address: k, Asked: h.Asked})
			delete(known, k)
		}
	}
	for i := range lists {
		lists[i].Rows = dropItems(lists[i].Rows, func(it *forge.Item) bool { return closed[it.RepoRef] })
	}
	return leave
}

func archived(repos []forge.Repo) map[string]bool {
	out := map[string]bool{}
	for i := range repos {
		if repos[i].Archived {
			out[repos[i].Ref] = true
		}
	}
	return out
}

func dropItems(items []forge.Item, drop func(*forge.Item) bool) []forge.Item {
	return slices.DeleteFunc(items, func(i forge.Item) bool { return drop(&i) })
}

// inAnyOrder is what in a new order each time, so that none waits for good
// behind others that never answer, or that use up what may be asked.
func inAnyOrder[T any](what []T) []T {
	out := slices.Clone(what)
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}
