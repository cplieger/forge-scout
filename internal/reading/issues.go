package reading

import (
	"context"
	"errors"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
)

func (r *Reader) issues(ctx context.Context, p *pass) error {
	repos, err := r.repos(ctx, p)
	if err != nil {
		return err
	}
	listed, refused := p.client.Issues(ctx)
	if refused != nil && sites.Ends(refused) {
		return refused
	}
	byRef := make(map[string]store.RepoID, len(repos))
	for id := range repos {
		byRef[repos[id].Ref.ID] = id
	}
	now := make(map[store.NumberID]*store.Issue, len(listed))
	for i := range listed {
		// The list of an account also names public ones nobody chose.
		if repo, ours := byRef[listed[i].Repo.ID]; ours {
			now[store.NumberID{RepoID: repo, Number: int64(listed[i].Ref.Number)}] = issueOf(&listed[i], p.began)
		}
	}
	left := unnamed(ctx, r, store.OpenIssues, repos, now, func(repo forgeapi.RepoRef, number int) (*store.Issue, error) {
		issue, open, err := p.client.Issue(ctx, repo, number)
		if err != nil || !open {
			return nil, err
		}
		return issueOf(&issue, p.began), nil
	})
	if left != nil && sites.Ends(left) {
		return left
	}
	return errors.Join(p.gap(), refused, left, r.save(ctx, p, func(tx *bolttable.Tx) error {
		return saveOpen(tx, p, store.OpenIssues, now, func(was *store.Issue) time.Time { return was.Read }, func(issue, _ *store.Issue) *store.Issue { return issue })
	}))
}

func issueOf(i *forgeapi.Issue, began time.Time) *store.Issue {
	return &store.Issue{
		Read: began, Created: i.CreatedAt, Updated: i.UpdatedAt, Title: i.Title, Author: i.Author, URL: i.WebURL,
		Machine: i.AuthorKind == forgeapi.AccountKindBot,
	}
}
