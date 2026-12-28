package poll

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
)

// Site is a site with all its connections: what one of them reads can be
// another one's work, so they are judged together.
type Site struct {
	Store *keep.Store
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
		rules := needs.Rules{Now: now, IdleAfter: 30 * 24 * time.Hour, Persons: persons, CanMerge: map[int64]forge.Known{}}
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
		return slices.Concat(needs.Items(all.Items, &rules), needs.Runs(failing, needs.HeldRuns(all.Runs, heads)), needs.Workflows(all.Workflows), needs.Findings(all.Findings))
	})
}
