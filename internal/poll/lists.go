package poll

import (
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
)

// name is how a list is called where its reading is kept.
func name(l *sites.ItemList) string {
	parts := []string{string(l.Kind)}
	switch {
	case l.Repo != "":
		parts = append(parts, "repository", l.Repo)
	case l.For.Owner:
		parts = append(parts, "owner", l.Of)
	case l.For.Opened:
		parts = append(parts, "opened")
	case l.For.Assigned:
		parts = append(parts, "assigned")
	case l.For.Review:
		parts = append(parts, "review")
	}
	return strings.Join(parts, " ")
}

// quiet marks those of write that are new and stand only in lists that were
// never read whole before.
func quiet(write []forge.Held, known map[forge.Address]*forge.Held, lists []sites.ItemList, reads map[string]keep.Read) {
	news := map[forge.Address]bool{}
	for i := range lists {
		if reads[name(&lists[i])].FirstWhole.IsZero() {
			continue
		}
		for j := range lists[i].Rows {
			news[lists[i].Rows[j].Address()] = true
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

// inAnyOrder is missing in a new order each time, so that none waits for good
// behind others that never answer.
func inAnyOrder(missing []forge.Address) []forge.Address {
	out := slices.Clone(missing)
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}
