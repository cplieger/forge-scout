package sites

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"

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

// RerunChecks runs the failed checks of a pull request's commit head again: failed,
// the runs that are known to have failed there, or where none is the one that the
// site names. A pull request that has another commit by now is refused.
func (r *Reader) RerunChecks(ctx context.Context, repo *forge.Repo, number int, head string, failed []int64) error {
	ref, err := r.Ref(repo)
	if err != nil {
		return err
	}
	now, err := r.c.ReadPR(ctx, ref, forgeapi.PRRef{Number: number})
	if err != nil {
		return err
	}
	if now.HeadSHA != head {
		return &forgeapi.Error{Kind: forgeapi.KindConflict, Code: forgeapi.CodeStaleHead}
	}
	if len(failed) == 0 {
		return r.c.RerunFailedChecks(ctx, ref, forgeapi.PRRef{Number: number}, head)
	}
	started := 0
	for _, id := range failed {
		again := r.c.RerunFailedRun(ctx, ref, forgeapi.RunRef{ID: id})
		if again == nil {
			started++
			continue
		}
		err = cmp.Or(err, again)
		// Whatever is not about this one run is about the others too.
		if fe, ok := errors.AsType[*forgeapi.Error](again); !ok || fe.Status != http.StatusNotFound && fe.Status != http.StatusForbidden && fe.Kind != forgeapi.KindConflict {
			break
		}
	}
	if err != nil && started > 0 {
		return fmt.Errorf("%w: %w", ErrPartly, err)
	}
	return err
}

// RerunRun runs what failed in a run again.
func (r *Reader) RerunRun(ctx context.Context, repo *forge.Repo, id int64) error {
	ref, err := r.Ref(repo)
	if err != nil {
		return err
	}
	return r.c.RerunFailedRun(ctx, ref, forgeapi.RunRef{ID: id})
}
