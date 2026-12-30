package poll

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/sites"
)

// Reread reads through reader what an action of the connection by changed, and says
// anew what waits at the site. Where it cannot read it, a round begins at once.
func (r *Rounds) Reread(ctx context.Context, by *keep.Connection, reader *sites.Reader, t *keep.Target) error {
	c := &Connection{Reader: reader, Store: r.c.Store, Owners: by.Owners, Site: by.Site, ID: by.ID}
	c.Modules = r.c.Modules(reader.Client())
	reader.Robot = r.c.Choices().Robot
	repos, err := c.Store.Repositories(ctx, c.ID)
	if err != nil {
		return err
	}
	var told Told
	its := slices.DeleteFunc(slices.Clone(repos), func(v forge.Repo) bool { return v.ForgeID != t.Repo.ForgeID })
	switch {
	case t.Kind == keep.TargetWorkflow && c.Workflows != nil:
		err = c.listWorkflows(ctx, &told, its)
	case t.Kind == keep.TargetRun && len(its) > 0:
		err = c.saveAsked(ctx, &told, reader.AskRuns(ctx, []sites.RunAsk{{Repo: its[0], ID: t.ID}}))
	default:
		err = c.item(ctx, &told, repos, forge.Address{Repo: t.Repo.Ref, Kind: forge.Kind(t.Kind), Number: int(t.ID)})
		if err == nil && t.Kind == string(forge.KindPullRequest) && t.Repo.ForgeID != 0 {
			err = c.ReadQueues(ctx, &told, t.Repo.ForgeID)
		}
	}
	if err != nil || len(told.Cut) > 0 {
		r.Refresh(by.ID)
	}
	return errors.Join(err, r.Judge(ctx, by.Site))
}

// item reads one item by its number, where it is known already.
func (c *Connection) item(ctx context.Context, told *Told, repos []forge.Repo, k forge.Address) error {
	known, err := c.Store.Known(ctx, c.ID)
	if err != nil {
		return err
	}
	if known[k] == nil {
		told.cut("items by their number", "not_known")
		return nil
	}
	reads, err := c.Store.Reads(ctx, c.ID)
	if err != nil {
		return err
	}
	_, err = c.ask(ctx, told, known, nil, []forge.Address{k}, repos, c.ours(repos, reads))
	return err
}

// Judge says anew what waits at a site.
func (r *Rounds) Judge(ctx context.Context, site int64) error {
	all, err := r.c.Store.Connections(ctx)
	if err != nil {
		return err
	}
	s := Site{Store: r.c.Store, ID: site, Choices: r.c.Choices()}
	for i := range all {
		if all[i].Site == site {
			s.Accounts = append(s.Accounts, Account{Login: all[i].Account, Person: all[i].Person, Shared: all[i].Shared})
		}
	}
	_, _, err = s.Judge(ctx, time.Now())
	return err
}
