package reading

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/days"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/forge-scout/internal/store"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/actions"
)

// runs reads the workflows of every repository, some beside each other. A
// repository that fails is named and the others go on, unless the reason holds
// for all of them.
func (r *Reader) runs(ctx context.Context, p *pass) error {
	repos, err := r.repos(ctx, p)
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var (
		side sync.WaitGroup
		mu   sync.Mutex
		done int
		bad  []error
	)
	places := make(chan struct{}, atOnce)
	for id := range repos {
		places <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		side.Go(func() {
			defer func() { <-places }()
			err := r.repoRuns(ctx, p, id, repos[id])
			if err != nil && sites.Ends(err) {
				stop(err)
			}
			mu.Lock()
			defer mu.Unlock()
			done++
			p.run.Progress(done, len(repos))
			if err != nil {
				bad = append(bad, fmt.Errorf("%s: %w", repos[id].Ref.DisplayPath, err))
			}
		})
	}
	side.Wait()
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return errors.Join(p.gap(), errors.Join(bad...))
}

// past is what was known of a repository's workflows before a reading.
type past struct {
	verdicts map[string]*store.Verdict // on today's main branch
	repo     store.Repository
}

func (r *Reader) past(ctx context.Context, id store.RepoID) (was past, err error) {
	was.verdicts = map[string]*store.Verdict{}
	err = r.DB.View(ctx, func(tx *bolttable.ReadTx) (err error) {
		if was.repo, _, err = store.Repositories.Get(tx, id); err != nil {
			return err
		}
		flows, err := store.All(tx, store.Workflows, store.InRepo(id))
		for w := range flows {
			if flow := flows[w]; flow.Branch == was.repo.Branch {
				was.verdicts[w.Path] = flow.Verdict
			}
		}
		return err
	})
	return was, err
}

// repoRuns reads the workflows and runs of one repository. When that fails,
// the verdicts from before stay, and the repository says why.
func (r *Reader) repoRuns(ctx context.Context, p *pass, id store.RepoID, repo forgeapi.Repository) error { //nolint:gocritic // hugeParam: a map holds it by value
	err := r.readRuns(ctx, p, id, &repo)
	if errors.Is(err, sites.ErrIncomplete) { // it has another main branch since a moment ago
		err = r.readRuns(ctx, p, id, &repo)
	}
	if err == nil || sites.Ends(err) {
		return err
	}
	return errors.Join(err, r.save(ctx, p, func(tx *bolttable.Tx) error {
		repo, found, getErr := store.Repositories.Get(tx.Read(), id)
		if getErr != nil || !found || repo.Connection != p.id {
			return getErr
		}
		repo.RunsCode = sites.Code(err)
		return store.Repositories.Put(tx, id, &repo)
	}))
}

func (r *Reader) readRuns(ctx context.Context, p *pass, id store.RepoID, site *forgeapi.Repository) error {
	ref := site.Ref
	was, err := r.past(ctx, id)
	if err != nil {
		return err
	}
	flows, listed, err := p.client.Workflows(ctx, ref)
	if err != nil {
		return err
	}
	since := lookFrom(p.began, &was.repo)
	runs, off, err := p.client.Runs(ctx, site, since)
	if err != nil {
		return err
	}
	all := p.began.Sub(was.repo.RunsOlder) >= time.Hour
	older, err := olderRuns(ctx, p, ref, was.verdicts, since, all)
	if err != nil {
		return err
	}
	whole := !was.repo.RunsRead.IsZero() && !since.After(was.repo.RunsRead)
	verdicts, pending := judge(was.verdicts, append(older, runs...), was.repo.Branch, since, whole)
	return r.save(ctx, p, func(tx *bolttable.Tx) error {
		now, found, err := store.Repositories.Get(tx.Read(), id)
		switch {
		case err != nil || !found || now.Connection != p.id || now.RunsRead.After(p.began):
			return err
		case now.Branch != was.repo.Branch:
			return sites.ErrIncomplete
		}
		now.RunsRead, now.RunsPending, now.RunsCode = p.began, pending, ""
		if all {
			now.RunsOlder = p.began
		}
		if err := errors.Join(store.Repositories.Put(tx, id, &now), days.Runs(tx, id, &now, runs, off, since, p.began)); err != nil {
			return err
		}
		if !listed {
			return saveSeen(tx, id, runs, verdicts, now.Branch, p.began)
		}
		return saveFlows(tx, id, flows, verdicts, now.Branch, p.began)
	})
}

// olderRuns asks singly for the runs that verdicts stand on and that were
// created before since, because each can have been started again. Failing ones
// always, the others only if all: they are many and seldom change.
func olderRuns(ctx context.Context, p *pass, ref forgeapi.RepoRef, verdicts map[string]*store.Verdict, since time.Time, all bool) ([]forgeapi.Run, error) {
	var out []forgeapi.Run
	for _, v := range verdicts {
		if v == nil || !v.Created.Before(since) || p.began.Sub(v.Created) > again || !v.Failing && !all {
			continue
		}
		run, found, err := p.client.Run(ctx, ref, v.Run)
		if err != nil {
			return nil, err
		}
		if found && run.State == forgeapi.RunCompleted {
			out = append(out, run)
		}
	}
	return out, nil
}

// saveSeen keeps the workflows of a site that has no list of them, as their
// runs tell. One that did not begin for as long as a first reading looks back
// is deleted: nobody says whether its file is still there. A pipeline has no
// file of its own and stays.
func saveSeen(tx *bolttable.Tx, repo store.RepoID, runs []forgeapi.Run, verdicts map[string]*store.Verdict, branch string, began time.Time) error {
	had, err := store.All(tx.Read(), store.Workflows, store.InRepo(repo))
	if err != nil {
		return err
	}
	for path, v := range verdicts {
		id := store.WorkflowID{RepoID: repo, Path: path}
		had[id] = store.Workflow{Name: cmp.Or(v.Name, "Pipeline"), Branch: branch, Verdict: v, Seen: v.Created}
	}
	for i := range runs {
		id := store.WorkflowID{RepoID: repo, Path: cmp.Or(runs[i].WorkflowPath, pipeline)}
		if flow, known := had[id]; known && runs[i].Branch == branch && runs[i].CreatedAt.After(flow.Seen) {
			flow.Seen = runs[i].CreatedAt
			had[id] = flow
		}
	}
	for id := range had {
		flow := had[id]
		flow.Read = began
		if flow.Branch != branch || flow.Verdict == nil || id.Path != pipeline && began.Sub(flow.Seen) > firstLook {
			err = store.Drop(tx, store.Workflows, id, id.Name())
		} else {
			err = store.Workflows.Put(tx, id, &flow)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// saveFlows keeps the workflows GitHub names and deletes the others: their
// files are gone, whatever runs of them remain.
func saveFlows(tx *bolttable.Tx, repo store.RepoID, listed []actions.Workflow, verdicts map[string]*store.Verdict, branch string, began time.Time) error {
	had, err := store.All(tx.Read(), store.Workflows, store.InRepo(repo))
	if err != nil {
		return err
	}
	for i := range listed {
		site := &listed[i]
		if site.State == actions.WorkflowDeleted {
			continue
		}
		id := store.WorkflowID{RepoID: repo, Path: site.Path}
		flow := had[id]
		delete(had, id)
		if flow.Branch != branch {
			flow.Branch, flow.Verdict = branch, nil
		}
		if v := verdicts[site.Path]; v != nil {
			flow.Verdict = v
		}
		// Its own name: a run can carry a title in place of it.
		flow.Read, flow.Name, flow.URL = began, site.Name, site.WebURL
		flow.SwitchedOff = site.State == actions.WorkflowDisabledInactivity
		if err := store.Workflows.Put(tx, id, &flow); err != nil {
			return err
		}
	}
	for id := range had {
		if err := store.Drop(tx, store.Workflows, id, id.Name()); err != nil {
			return err
		}
	}
	return nil
}
