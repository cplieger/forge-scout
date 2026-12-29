package sites

import (
	"context"
	"errors"
	"fmt"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forgeapi/v3"
)

// Each of these sends one change of a person's to the site, and never sends it
// again by itself.

// Close closes a pull request or an issue. One that is closed stays so.
func (r *Reader) Close(ctx context.Context, repo *forge.Repo, kind forge.Kind, number int) error {
	ref, err := r.Ref(repo)
	if err != nil {
		return err
	}
	if kind == forge.KindIssue {
		_, err = r.c.CloseIssue(ctx, ref, forgeapi.IssueRef{Number: number}, forgeapi.IssueClose{})
	} else {
		_, err = r.c.ClosePR(ctx, ref, forgeapi.PRRef{Number: number})
	}
	return err
}

// Reopen opens it again. A merged pull request stays closed.
func (r *Reader) Reopen(ctx context.Context, repo *forge.Repo, kind forge.Kind, number int) error {
	ref, err := r.Ref(repo)
	if err != nil {
		return err
	}
	if kind == forge.KindIssue {
		_, err = r.c.ReopenIssue(ctx, ref, forgeapi.IssueRef{Number: number})
	} else {
		_, err = r.c.ReopenPR(ctx, ref, forgeapi.PRRef{Number: number})
	}
	return err
}

// ErrPartly says that a site did the first part of a change and not the rest.
var ErrPartly = errors.New("sites: a part of it is done")

// Label puts the labels add on it and takes remove off.
func (r *Reader) Label(ctx context.Context, repo *forge.Repo, kind forge.Kind, number int, add, remove []string) error {
	ref, err := r.Ref(repo)
	if err != nil {
		return err
	}
	target := forgeapi.LabelTarget{PR: forgeapi.PRRef{Number: number}}
	if kind == forge.KindIssue {
		target = forgeapi.LabelTarget{Issue: forgeapi.IssueRef{Number: number}}
	}
	if len(add) > 0 {
		if err := r.c.AddLabels(ctx, ref, target, add); err != nil {
			return err
		}
	}
	if len(remove) == 0 {
		return nil
	}
	if err := r.c.RemoveLabels(ctx, ref, target, remove); err != nil {
		if len(add) > 0 || len(remove) > 1 {
			err = fmt.Errorf("%w: %w", ErrPartly, err)
		}
		return err
	}
	return nil
}

// RerunChecks runs the failed checks of a pull request's commit head again.
func (r *Reader) RerunChecks(ctx context.Context, repo *forge.Repo, number int, head string) error {
	ref, err := r.Ref(repo)
	if err != nil {
		return err
	}
	return r.c.RerunFailedChecks(ctx, ref, forgeapi.PRRef{Number: number}, head)
}

// RerunRun runs what failed in a run again.
func (r *Reader) RerunRun(ctx context.Context, repo *forge.Repo, id int64) error {
	ref, err := r.Ref(repo)
	if err != nil {
		return err
	}
	return r.c.RerunFailedRun(ctx, ref, forgeapi.RunRef{ID: id})
}
