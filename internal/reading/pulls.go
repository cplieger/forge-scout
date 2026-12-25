package reading

import (
	"context"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/github"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
)

// repos reads the repositories of the connection and keeps them.
func (r *Reader) repos(ctx context.Context, p *pass) (map[store.RepoID]forgeapi.Repository, error) {
	listed, err := p.client.Repos(ctx)
	if err != nil {
		return nil, err
	}
	now := make(map[store.RepoID]forgeapi.Repository, len(listed))
	for i := range listed {
		now[store.RepoID{Server: p.conn.Server, Repo: listed[i].ForgeID}] = listed[i]
	}
	return now, r.save(ctx, p, func(tx *bolttable.Tx) error { return saveRepos(tx, p, now) })
}

func saveRepos(tx *bolttable.Tx, p *pass, now map[store.RepoID]forgeapi.Repository) error {
	had, err := store.ReposOf(tx.Read(), p.id)
	if err != nil {
		return err
	}
	for id := range now {
		repo, site := had[id], now[id]
		if repo.Read.After(p.began) {
			continue
		}
		seen(&repo, &site)
		repo.Read, repo.Connection, repo.Missed = p.began, p.id, 0
		if failed := store.Repositories.Put(tx, id, &repo); failed != nil {
			return failed
		}
	}
	for id := range had {
		repo := had[id]
		if _, still := now[id]; still || repo.Read.After(p.began) {
			continue
		}
		repo.Missed++
		if repo.Missed >= gone {
			err = store.DropRepo(tx, id)
		} else {
			err = store.Repositories.Put(tx, id, &repo)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// seen brings repo to what the site says about it.
func seen(repo *store.Repository, site *forgeapi.Repository) {
	branch := site.Affordances.DefaultBranch
	if repo.Branch != branch { // what was judged was another branch
		repo.RunsRead, repo.RunsPending = time.Time{}, time.Time{}
	}
	repo.Path, repo.Branch = site.Ref.DisplayPath, branch
	repo.Private = site.Visibility != forgeapi.VisibilityPublic
}

func (r *Reader) pulls(ctx context.Context, p *pass) error {
	repos, err := r.repos(ctx, p)
	if err != nil {
		return err
	}
	listed, err := p.client.Pulls(ctx)
	if err != nil {
		return err
	}
	now := make(map[store.PullID]*store.Pull, len(listed))
	for i := range listed {
		repo := store.RepoID{Server: p.conn.Server, Repo: listed[i].RepoForgeID}
		if _, ours := repos[repo]; ours {
			now[store.PullID{RepoID: repo, Number: int64(listed[i].Ref.Number)}] = pullOf(&listed[i], p.began)
		}
	}
	return r.save(ctx, p, func(tx *bolttable.Tx) error {
		for repo := range repos {
			if err := missPulls(tx, repo, now, p.began); err != nil {
				return err
			}
		}
		for id, pull := range now {
			if err := store.PullRequests.Put(tx, id, pull); err != nil {
				return err
			}
		}
		return nil
	})
}

// missPulls goes through the stored pull requests of repo. What a later
// reading wrote it takes out of now, so that it stays; what now does not name
// it counts as missed, and deletes when that happened twice.
func missPulls(tx *bolttable.Tx, repo store.RepoID, now map[store.PullID]*store.Pull, began time.Time) error {
	had, err := store.All(tx.Read(), store.PullRequests, store.InRepo(repo))
	if err != nil {
		return err
	}
	for id := range had {
		pull := had[id]
		if pull.Read.After(began) {
			delete(now, id)
			continue
		}
		if now[id] != nil {
			continue
		}
		pull.Missed++
		if pull.Missed >= gone {
			_, err = store.PullRequests.Delete(tx, id)
		} else {
			err = store.PullRequests.Put(tx, id, &pull)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func pullOf(p *forgeapi.PullRequest, began time.Time) *store.Pull {
	return &store.Pull{
		Read: began, Created: p.CreatedAt, Updated: p.UpdatedAt, Title: p.Title, Author: p.Author, URL: p.WebURL, Head: p.HeadSHA, Target: p.TargetBranch,
		Checks: github.ChecksOf(p), Machine: p.AuthorKind == forgeapi.AccountKindBot, Draft: p.Draft,
		Mergeable: p.Action.Mergeable == forgeapi.SupportYes && p.Action.MergeBlocked == forgeapi.MergeBlockNone,
		Merges:    p.Action.AutoMergeArmed == forgeapi.SupportYes,
	}
}
