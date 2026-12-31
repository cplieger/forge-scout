package poll

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
)

// idleAfter is when an item waits as idle where nobody chose.
const idleAfter = 30 * 24 * time.Hour

// Choices are what a person chose about the reading. The zero value reads
// everything and leaves nothing out.
type Choices struct {
	// Unread reports a repository nobody wants to read, at the site with this web address,
	// and NoFindings one whose findings of a kind nobody wants to.
	Unread     func(site string, r *forge.Repo) bool
	NoFindings func(site string, r *forge.Repo, kind forge.FindingKind) bool
	// Robot reports an account that counts as a robot.
	Robot func(login string) bool
	// Every is the time between two rounds of one connection.
	Every time.Duration
	// Branches are those that count beside the default one, by a repository's path;
	// nil for none.
	Branches func(path string) []string
	// IdleAfter is how long nothing happens to an item before it waits.
	IdleAfter time.Duration
}

// Site is a site with all its connections: what one of them reads can be
// another one's work, so they are judged together.
type Site struct {
	Store *keep.Store
	// Choices are what the person chose.
	Choices Choices
	// Accounts are those that are connected there.
	Accounts []Account
	ID       int64
}

// Account is an account at a site: of Person, everybody's, or of nobody any more.
type Account struct {
	Login  string
	Person int64
	Shared bool
}

// logins are the accounts of person and everybody's, in lower case.
func (s *Site) logins(person int64) map[string]bool {
	of := map[string]bool{}
	for _, a := range s.Accounts {
		if a.Shared || a.Person != 0 && a.Person == person {
			of[strings.ToLower(a.Login)] = true
		}
	}
	return of
}

// forEach are the reasons that the items have for everybody, and those they have for one
// person alone, since an account of theirs opened it, is assigned or is asked: the most
// pressing first.
func (s *Site) forEach(all *keep.Stand, rules *needs.Rules) []needs.Waiting {
	type key struct {
		forge.Address
		needs.Reason
	}
	rules.Persons = s.logins(0)
	items := s.Choices.items(all.Items)
	waits, told, at := needs.Items(items, rules), map[key]bool{}, make(map[forge.Address]*forge.Item, len(items))
	for i := range waits {
		told[key{waits[i].Item, waits[i].Reason}] = true
	}
	for i := range items {
		at[items[i].Address()] = &items[i]
	}
	last := int64(0)
	for i := range all.Theirs {
		t := &all.Theirs[i]
		if t.Person != last {
			last, rules.Persons = t.Person, s.logins(t.Person)
		}
		it := *at[t.Address]
		it.Why = t.Why
		for _, w := range needs.Items([]forge.Item{it}, rules) {
			if !told[key{w.Item, w.Reason}] {
				w.Person = t.Person
				waits = append(waits, w)
			}
		}
	}
	slices.SortStableFunc(waits, func(a, b needs.Waiting) int {
		return cmp.Compare(slices.Index(needs.Reasons, a.Reason), slices.Index(needs.Reasons, b.Reason))
	})
	return waits
}

// Judge says anew what waits at the site, from what is stored, and how many
// reasons that are.
func (s *Site) Judge(ctx context.Context, now time.Time) (waits int, changed bool, err error) {
	return s.Store.Judge(ctx, s.ID, now, func(all *keep.Stand) []needs.Waiting {
		rules := needs.Rules{Now: now, IdleAfter: cmp.Or(s.Choices.IdleAfter, idleAfter), People: len(s.Accounts) > 0, CanMerge: map[int64]forge.Known{}}
		branches, heads := map[int64][]string{}, map[int64]map[string]bool{}
		for i := range all.Repositories {
			r := &all.Repositories[i]
			rules.CanMerge[r.ForgeID], branches[r.ForgeID], heads[r.ForgeID] = r.Push, r.Counting(), map[string]bool{}
		}
		for i := range all.Items {
			if of := heads[all.Items[i].RepoID]; of != nil {
				of[all.Items[i].Head] = true
			}
		}
		failing := needs.Judge(all.Runs, branches, needs.DefinedBy(all.Workflows, all.Listed), now)
		return slices.Concat(s.forEach(all, &rules), needs.Runs(failing, needs.HeldRuns(all.Runs, heads)), needs.Workflows(all.Workflows), needs.Findings(all.Findings))
	})
}

// items are all with the robots the person named.
func (c *Choices) items(all []forge.Item) []forge.Item {
	if c.Robot == nil {
		return all
	}
	for i := range all {
		if c.Robot(all[i].Author) {
			all[i].Robot = forge.Yes
		}
	}
	return all
}
