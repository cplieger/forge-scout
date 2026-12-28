package poll

import (
	"context"
	"strings"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/needs"
)

// Judge says anew what waits at the connection's site, from what is stored.
func (c *Connection) Judge(ctx context.Context, now time.Time, first bool, told *Told) error {
	repos, err := c.Store.Repositories(ctx, c.ID)
	if err != nil {
		return err
	}
	items, err := c.Store.SiteItems(ctx, c.Site)
	if err != nil {
		return err
	}
	runs, err := c.Store.JudgingRuns(ctx, c.ID)
	if err != nil {
		return err
	}
	pending, err := c.Store.PendingRuns(ctx, c.ID)
	if err != nil {
		return err
	}
	rules := needs.Rules{Now: now, IdleAfter: 30 * 24 * time.Hour, Persons: map[string]bool{strings.ToLower(c.Reader.Login()): true}, CanMerge: map[int64]forge.Known{}}
	branches, heads := map[int64][]string{}, map[int64]map[string]bool{}
	for i := range repos {
		rules.CanMerge[repos[i].ForgeID] = repos[i].Push
		branches[repos[i].ForgeID] = []string{repos[i].DefaultBranch}
		heads[repos[i].ForgeID] = map[string]bool{}
	}
	for i := range items {
		if of := heads[items[i].RepoID]; of != nil {
			of[items[i].Head] = true
		}
	}
	waits := needs.Items(items, &rules)
	waits = append(waits, needs.Runs(needs.Judge(runs, branches, nil, now), needs.HeldRuns(append(runs, pending...), heads))...)
	told.Waits = len(waits)
	told.WaitsChanged, err = c.Store.SaveWaiting(ctx, c.Site, now, first, waits)
	return err
}
