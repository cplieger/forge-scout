package sites

import (
	"context"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forgeapi/v3"
)

// One is an item as its site has it now, with its text.
type One struct {
	Text string
	// State is open, closed or merged.
	State string
	forge.Item
}

// One reads one item.
func (r *Reader) One(ctx context.Context, repo *forge.Repo, kind forge.Kind, number int) (*One, error) {
	ref, err := r.Ref(repo)
	if err != nil {
		return nil, err
	}
	if kind == forge.KindIssue {
		v, failed := r.c.ReadIssue(ctx, ref, forgeapi.IssueRef{Number: number})
		if failed != nil {
			return nil, failed
		}
		return &One{Text: v.Body, State: v.State.String(), Item: r.issueOf(&v, forge.Why{})}, nil
	}
	v, err := r.c.ReadPR(ctx, ref, forgeapi.PRRef{Number: number})
	if err != nil {
		return nil, err
	}
	return &One{Text: v.Body, State: v.State.String(), Item: r.pullOf(&v, forge.Why{}, true)}, nil
}

// Labels reads the labels a repository has.
func (r *Reader) Labels(ctx context.Context, repo *forge.Repo) List[forgeapi.Label] {
	ref, err := r.Ref(repo)
	if err != nil {
		return Refused[forgeapi.Label](repo.Ref, err)
	}
	return Walk(ctx, repo.Ref, func(l *forgeapi.Label) forgeapi.Label { return *l }, func(ctx context.Context, opts ...forgeapi.ListOption) (forgeapi.Page[forgeapi.Label], error) {
		return r.c.ListLabels(ctx, ref, opts...)
	})
}
