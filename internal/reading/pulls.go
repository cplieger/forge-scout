package reading

import (
	"context"
	"errors"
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

// saveRepos keeps the repositories a whole list named and deletes the others:
// GitHub counts that list, so what it leaves out was taken from the App.
func saveRepos(tx *bolttable.Tx, p *pass, now map[store.RepoID]forgeapi.Repository) error {
	for id := range now {
		repo, _, err := store.Repositories.Get(tx.Read(), id)
		if err != nil {
			return err
		}
		if repo.Read.After(p.began) { // also when another account has it now
			continue
		}
		site := now[id]
		seen(&repo, &site)
		repo.Read, repo.Connection = p.began, p.id
		if err := store.Repositories.Put(tx, id, &repo); err != nil {
			return err
		}
	}
	had, err := store.ReposOf(tx.Read(), p.id)
	for id := range had {
		if _, still := now[id]; still || had[id].Read.After(p.began) || err != nil {
			continue
		}
		err = store.DropRepo(tx, id)
	}
	return err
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
	missed, err := r.unnamed(ctx, repos, now)
	if err != nil {
		return err
	}
	left := r.askFor(ctx, p, repos, missed, now)
	if left != nil && github.Ends(left) {
		return left
	}
	return errors.Join(left, r.save(ctx, p, func(tx *bolttable.Tx) error { return savePulls(tx, p, now) }))
}

// unnamed are the stored pull requests of repos that now does not name.
func (r *Reader) unnamed(ctx context.Context, repos map[store.RepoID]forgeapi.Repository, now map[store.PullID]*store.Pull) (out []store.PullID, err error) {
	err = r.DB.View(ctx, func(tx *bolttable.ReadTx) error {
		return store.PullRequests.Scan(tx, bolttable.Range{}, func(id store.PullID, _ *store.Pull) (bool, error) {
			if _, ours := repos[id.RepoID]; ours && now[id] == nil {
				out = append(out, id)
			}
			return true, nil
		})
	})
	return out, err
}

// askFor asks for each of ids by itself, since the list comes from GitHub's
// search, which can lag behind. It puts what is open into now, and nil for
// what is not.
func (r *Reader) askFor(ctx context.Context, p *pass, repos map[store.RepoID]forgeapi.Repository, ids []store.PullID, now map[store.PullID]*store.Pull) error {
	var bad []error
	if len(ids) > oneByOne {
		ids, bad = ids[:oneByOne], append(bad, github.ErrIncomplete)
	}
	for _, id := range ids {
		pull, open, err := p.client.Pull(ctx, repos[id.RepoID].Ref, int(id.Number))
		switch {
		case err != nil && github.Ends(err):
			return err
		case err != nil:
			bad = append(bad, err)
		case open:
			now[id] = pullOf(&pull, p.began)
		default:
			now[id] = nil
		}
	}
	return errors.Join(bad...)
}

// savePulls writes what now names and deletes what it holds nil for. Between
// the reading and now its repository can have been taken from the App, or a
// later reading been quicker: then that stands.
func savePulls(tx *bolttable.Tx, p *pass, now map[store.PullID]*store.Pull) error {
	for id, pull := range now {
		repo, _, err := store.Repositories.Get(tx.Read(), id.RepoID)
		if err != nil {
			return err
		}
		was, _, err := store.PullRequests.Get(tx.Read(), id)
		if err != nil {
			return err
		}
		if repo.Connection != p.id || was.Read.After(p.began) {
			continue
		}
		if pull == nil {
			_, err = store.PullRequests.Delete(tx, id)
		} else {
			err = store.PullRequests.Put(tx, id, pull)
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
