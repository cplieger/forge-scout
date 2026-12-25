package reading

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
)

// repos reads the repositories of the connection, keeps them, and answers those
// it reads. Of a repository two connections can see, one has it.
func (r *Reader) repos(ctx context.Context, p *pass) (map[store.RepoID]forgeapi.Repository, error) {
	listed, gaps, err := p.client.Repos(ctx)
	if err != nil {
		return nil, err
	}
	p.accounts = gaps
	now := make(map[store.RepoID]forgeapi.Repository, len(listed))
	for i := range listed {
		if _, out := p.conn.LeftOut[listed[i].ForgeID]; !out {
			now[store.RepoID{Server: p.conn.Server, Repo: listed[i].ForgeID}] = listed[i]
		}
	}
	return now, r.save(ctx, p, func(tx *bolttable.Tx) error { return saveRepos(tx, p, now) })
}

// others is how long a repository stays with the connection that read it last:
// long enough for a site that is away for a moment.
const others = time.Hour

// saveRepos keeps the repositories a list named, takes out of now what another
// connection reads, and deletes what the list no longer names: a site counts
// it, so that was taken from the key. Only a list with a gap deletes nothing.
func saveRepos(tx *bolttable.Tx, p *pass, now map[store.RepoID]forgeapi.Repository) error {
	for id := range now {
		site := now[id]
		ours, err := saveRepo(tx, p, id, &site)
		if err != nil {
			return err
		}
		if !ours {
			delete(now, id)
		}
	}
	if len(p.accounts) > 0 {
		return nil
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

// saveRepo keeps one repository, unless another connection reads it: then it is
// not ours.
func saveRepo(tx *bolttable.Tx, p *pass, id store.RepoID, site *forgeapi.Repository) (ours bool, err error) {
	repo, had, err := store.Repositories.Get(tx.Read(), id)
	if err != nil || had && repo.Connection != p.id && p.began.Sub(repo.Read) < others {
		return false, err
	}
	if !had || p.began.Before(repo.Found) { // readings begin beside each other
		repo.Found = p.began
	}
	if !repo.Read.After(p.began) {
		seen(&repo, site)
		repo.Read, repo.Connection = p.began, p.id
	}
	return true, store.Repositories.Put(tx, id, &repo)
}

// gap is the error of a pass that could not see every account. It also notes
// more, the accounts whose list was not whole for a reason of its own.
func (p *pass) gap(more ...string) error {
	var err error
	if len(p.accounts) > 0 {
		err = fmt.Errorf("%w: %s", sites.ErrNoAccount, strings.Join(p.accounts, ", "))
	}
	for _, account := range more {
		if !slices.Contains(p.accounts, account) {
			p.accounts = append(p.accounts, account)
		}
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
	listed, gaps, refused := p.client.Pulls(ctx, func(repo int64) bool {
		_, ours := repos[store.RepoID{Server: p.conn.Server, Repo: repo}]
		return ours
	})
	if refused != nil && sites.Ends(refused) {
		return refused
	}
	now := make(map[store.NumberID]*store.Pull, len(listed))
	for i := range listed {
		repo := store.RepoID{Server: p.conn.Server, Repo: listed[i].RepoForgeID}
		now[store.NumberID{RepoID: repo, Number: int64(listed[i].Ref.Number)}] = pullOf(&listed[i], p.began)
	}
	left := unnamed(ctx, r, store.PullRequests, repos, now, func(repo forgeapi.RepoRef, number int) (*store.Pull, error) {
		pull, open, err := p.client.Pull(ctx, repo, number)
		if err != nil || !open {
			return nil, err
		}
		return pullOf(&pull, p.began), nil
	})
	for _, pull := range now {
		switch {
		case pull == nil:
		case pull.Checks == store.ChecksUnread:
			left = errors.Join(left, sites.ErrIncomplete)
		case pull.Checks == store.ChecksNotAllowed && len(p.lacks) == 0:
			p.lacks = []string{"checks"}
		}
	}
	return errors.Join(p.gap(gaps...), refused, left, r.save(ctx, p, func(tx *bolttable.Tx) error {
		return saveOpen(tx, p, store.PullRequests, now, store.PullName, func(was *store.Pull) time.Time { return was.Read }, withChecks)
	}))
}

// withChecks is pull, with the checks known of the same version where they
// were not read this time: a failure is not forgotten for that.
func withChecks(pull, was *store.Pull) *store.Pull {
	if pull.Checks != store.ChecksUnread {
		return pull
	}
	pull.Checks = store.ChecksUnknown
	if was.Head == pull.Head && was.Checks != "" {
		pull.Checks = was.Checks
	}
	return pull
}

func pullOf(p *forgeapi.PullRequest, began time.Time) *store.Pull {
	return &store.Pull{
		Read: began, Created: p.CreatedAt, Updated: p.UpdatedAt, Title: p.Title, Author: p.Author, URL: p.WebURL, Head: p.HeadSHA, Target: p.TargetBranch,
		Reviewers: p.Reviewers, Assignees: p.Assignees,
		Checks: sites.ChecksOf(p), Machine: p.AuthorKind == forgeapi.AccountKindBot, Draft: p.Draft,
		Mergeable: p.Action.Mergeable == forgeapi.SupportYes && p.Action.MergeBlocked == forgeapi.MergeBlockNone,
		Merges:    p.Action.AutoMergeArmed == forgeapi.SupportYes,
	}
}
