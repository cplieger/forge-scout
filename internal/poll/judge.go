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
	// Unread reports a repository nobody wants to read.
	Unread func(r *forge.Repo) bool
	// Robot reports an account that counts as a robot.
	Robot func(login string) bool
	// Every is the time between two rounds of one connection.
	Every time.Duration
	// Branches are those that count beside the default one, by a repository's path;
	// nil for none.
	Branches func(path string) []string
	// ForksFindings reads the findings of forks too.
	ForksFindings bool
	// IdleAfter is how long nothing happens to an item before it waits.
	IdleAfter time.Duration
}

// Site is a site with all its connections: what one of them reads can be
// another one's work, so they are judged together.
type Site struct {
	Store *keep.Store
	// Choices are what the person chose.
	Choices Choices
	// Persons are the logins of the person's own accounts there, a robot's
	// left out.
	Persons []string
	ID      int64
}

// Judge says anew what waits at the site, from what is stored, and how many
// reasons that are.
func (s *Site) Judge(ctx context.Context, now time.Time) (waits int, changed bool, err error) {
	persons := map[string]bool{}
	for _, login := range s.Persons {
		persons[strings.ToLower(login)] = true
	}
	return s.Store.Judge(ctx, s.ID, now, func(all *keep.Stand) []needs.Waiting {
		rules := needs.Rules{Now: now, IdleAfter: cmp.Or(s.Choices.IdleAfter, idleAfter), Persons: persons, CanMerge: map[int64]forge.Known{}}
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
		return slices.Concat(needs.Items(s.Choices.items(all.Items), &rules), needs.Runs(failing, needs.HeldRuns(all.Runs, heads)), needs.Workflows(all.Workflows), needs.Findings(all.Findings))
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
