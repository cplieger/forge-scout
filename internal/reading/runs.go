package reading

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/forge-scout/internal/github"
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
			err := r.repoRuns(ctx, p, id, repos[id].Ref)
			if err != nil && github.Ends(err) {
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
	return errors.Join(bad...)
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
// the verdicts from before stay.
func (r *Reader) repoRuns(ctx context.Context, p *pass, id store.RepoID, ref forgeapi.RepoRef) error {
	was, err := r.past(ctx, id)
	if err != nil {
		return err
	}
	since := lookFrom(p.began, &was.repo, was.verdicts)
	flows, err := p.client.Workflows(ctx, ref)
	if err != nil {
		return err
	}
	runs, err := p.client.Runs(ctx, ref, since)
	if err != nil {
		return err
	}
	whole := !was.repo.RunsRead.IsZero() && !since.After(was.repo.RunsRead)
	said := judge(was.verdicts, runs, was.repo.Branch, since, whole)
	return r.save(ctx, p, func(tx *bolttable.Tx) error {
		now, found, err := store.Repositories.Get(tx.Read(), id)
		if err != nil || !found || now.RunsRead.After(p.began) || now.Branch != was.repo.Branch {
			return err
		}
		now.RunsRead, now.RunsPending = p.began, said.pending
		if err := store.Repositories.Put(tx, id, &now); err != nil {
			return err
		}
		return saveFlows(tx, id, byPath(flows), &said, now.Branch, p.began)
	})
}

// byPath is flows by their file, those whose file is gone with nil.
func byPath(flows []actions.Workflow) map[string]*actions.Workflow {
	out := make(map[string]*actions.Workflow, len(flows))
	for i := range flows {
		w := &flows[i]
		if w.State != actions.WorkflowDeleted {
			out[w.Path] = w
		} else if _, again := out[w.Path]; !again { // a new workflow can have the file of an old one
			out[w.Path] = nil
		}
	}
	return out
}

// saveFlows keeps the workflows of a repository: those GitHub names, and those
// it never named but that ran. One whose file is gone is deleted.
func saveFlows(tx *bolttable.Tx, repo store.RepoID, listed map[string]*actions.Workflow, said *judged, branch string, began time.Time) error {
	had, err := store.All(tx.Read(), store.Workflows, store.InRepo(repo))
	if err != nil {
		return err
	}
	paths := map[string]bool{}
	for id := range had {
		paths[id.Path] = true
	}
	for path := range listed {
		paths[path] = true
	}
	for path := range said.verdicts {
		paths[path] = true
	}
	for path := range paths {
		id := store.WorkflowID{RepoID: repo, Path: path}
		flow := had[id]
		site, named := listed[path]
		if site == nil && (named || flow.Listed) {
			_, err = store.Workflows.Delete(tx, id)
		} else {
			update(&flow, site, said.verdicts[path], said.names[path], branch)
			flow.Read = began
			err = store.Workflows.Put(tx, id, &flow)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// update brings flow to what was read: site is what GitHub says about it, nil
// for nothing, and v its new verdict, nil when the old one stands.
func update(flow *store.Workflow, site *actions.Workflow, v *store.Verdict, name, branch string) {
	if flow.Branch != branch {
		flow.Branch, flow.Verdict = branch, nil
	}
	if v != nil {
		flow.Verdict, flow.Name = v, name
	}
	if site != nil { // its own name: a run can carry a title in place of it
		flow.Listed, flow.Name, flow.URL = true, site.Name, site.WebURL
		flow.SwitchedOff = site.State == actions.WorkflowDisabledInactivity
	}
}
