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
	// LeavesOut reports an item that waits for nobody by a rule.
	LeavesOut func(it *forge.Item) bool
	// Robot reports an account that counts as a robot.
	Robot func(login string) bool
	// Every is the time between two rounds of one connection.
	Every time.Duration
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
			rules.CanMerge[r.ForgeID], branches[r.ForgeID], heads[r.ForgeID] = r.Push, []string{r.DefaultBranch}, map[string]bool{}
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

// items are those of all that no rule leaves out, with the robots the person
// named.
func (c *Choices) items(all []forge.Item) []forge.Item {
	left := make([]forge.Item, 0, len(all))
	for i := range all {
		it := all[i]
		if c.LeavesOut != nil && c.LeavesOut(&it) {
			continue
		}
		if c.Robot != nil && c.Robot(it.Author) {
			it.Robot = forge.Yes
		}
		if c.Robot != nil && it.LastWord != nil && c.Robot(it.LastWord.By) {
			it.LastWord = nil
		}
		left = append(left, it)
	}
	return left
}
