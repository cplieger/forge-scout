package main

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/modules/workflows"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/sites"
)

var counting sync.Mutex

func count(rep *report, unchanged bool) {
	counting.Lock()
	defer counting.Unlock()
	rep.Calls++
	if unchanged {
		rep.Free++
	}
}

// reading is one reading with nothing known before.
type reading struct {
	now      time.Time
	r        *sites.Reader
	rep      *report
	branches map[int64][]string
	items    map[string]forge.Item
	repos    []forge.Repo
	runs     []forge.Run
}

// read makes one reading and judges it.
func read(ctx context.Context, r *sites.Reader, owners []string, now time.Time, rep *report) {
	g := &reading{r: r, rep: rep, now: now, branches: map[int64][]string{}, items: map[string]forge.Item{}}
	g.readRepositories(ctx, owners)
	g.readItems(ctx, owners)
	g.judgeItems()
	g.readRuns(ctx)
	g.judgeRuns(g.readWorkflows(ctx))
}

func (g *reading) readRepositories(ctx context.Context, owners []string) {
	for _, l := range g.r.Repositories(ctx, owners) {
		cut(g.rep, "repositories "+l.Of, l.Cut)
		for i := range l.Rows {
			if l.Rows[i].Archived {
				g.rep.Counts["archived"]++
				continue
			}
			g.repos = append(g.repos, l.Rows[i])
			g.branches[l.Rows[i].ForgeID] = []string{l.Rows[i].DefaultBranch}
		}
	}
	g.rep.Counts["repositories"] = len(g.repos)
}

func (g *reading) readItems(ctx context.Context, owners []string) {
	open := map[string]bool{}
	lists := g.r.Items(ctx, owners, time.Time{})
	for i := range lists {
		l := &lists[i]
		cut(g.rep, "items "+l.Of, l.Cut)
		for i := range l.Rows {
			g.add(&l.Rows[i])
			open[l.Rows[i].RepoRef] = open[l.Rows[i].RepoRef] || l.Rows[i].Kind == forge.KindPullRequest
		}
	}
	if !g.r.NeedsPullRequests() {
		return
	}
	with := slices.DeleteFunc(slices.Clone(g.repos), func(r forge.Repo) bool { return !open[r.Ref] })
	lists = g.r.InRepositories(ctx, forge.KindPullRequest, with, time.Time{})
	for i := range lists {
		l := &lists[i]
		cut(g.rep, "pull requests "+l.Repo, l.Cut)
		for i := range l.Rows {
			g.add(&l.Rows[i])
		}
	}
}

// add keeps it once, for everything any list keeps it for. An item of an
// archived repository is not the owner's work.
func (g *reading) add(it *forge.Item) {
	kept := *it
	if kept.Why.Owner && !slices.ContainsFunc(g.repos, func(r forge.Repo) bool { return r.Ref == it.RepoRef }) {
		kept.Why.Owner = false
	}
	key := string(it.Kind) + " " + it.RepoRef + " " + strconv.Itoa(it.Number)
	if was, ok := g.items[key]; ok {
		kept.Why = kept.Why.Or(was.Why)
		kept.LastWord = cmp.Or(kept.LastWord, was.LastWord)
	}
	g.items[key] = kept
}

func (g *reading) judgeItems() {
	rules := needs.Rules{Now: g.now, IdleAfter: 30 * 24 * time.Hour, Persons: map[string]bool{strings.ToLower(g.r.Login()): true}, CanMerge: map[int64]forge.Known{}}
	for i := range g.repos {
		rules.CanMerge[g.repos[i].ForgeID] = forge.Yes
	}
	for key := range g.items {
		it := g.items[key]
		g.rep.Counts[string(it.Kind)]++
		g.rep.Items = append(g.rep.Items, item{Repo: it.Repo, Kind: string(it.Kind), Labels: it.Labels, Number: it.Number, Why: why(it.Why)})
		for _, reason := range needs.Item(&it, &rules) {
			g.rep.Waiting = append(g.rep.Waiting, waiting{Reason: reason, Repo: it.Repo, Kind: string(it.Kind), What: it.Author, Number: it.Number, Since: it.Updated})
		}
	}
}

func (g *reading) readRuns(ctx context.Context) {
	asks := make([]sites.RunsAsk, len(g.repos))
	for i := range g.repos {
		asks[i] = sites.RunsAsk{Repo: g.repos[i], Since: g.now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -runDays)}
	}
	for _, l := range g.r.Runs(ctx, asks) {
		cut(g.rep, "runs "+l.Of, l.Cut)
		g.runs = append(g.runs, l.Rows...)
	}
	g.rep.Counts["runs"] = len(g.runs)
}

// readWorkflows reads which workflows there are, and the newest ended runs of
// each that no judged run is known of.
func (g *reading) readWorkflows(ctx context.Context) map[int64]needs.Defined {
	if !workflows.Offered(g.r.Client()) {
		return nil
	}
	judged := g.judged()
	defined := map[int64]needs.Defined{}
	var asks []sites.WorkflowAsk
	for i, l := range (workflows.Source{}).List(ctx, g.r, g.repos) {
		cut(g.rep, "workflows "+l.Of, l.Cut)
		if !l.Whole() {
			continue
		}
		d := needs.Defined{Asked: l.Asked, Paths: map[string]bool{}}
		for j := range l.Rows {
			w := &l.Rows[j]
			if w.State == forge.WorkflowDeleted {
				continue
			}
			d.Paths[w.Path] = true
			g.judgeWorkflow(w, g.repos[i].Path)
			if !judged[line{w.Path, w.RepoID}] {
				asks = append(asks, sites.WorkflowAsk{Repo: g.repos[i], Workflow: *w})
			}
		}
		defined[g.repos[i].ForgeID] = d
	}
	g.rep.Counts["quiet_workflows"] = len(asks)
	for _, l := range (workflows.Source{}).Newest(ctx, g.r, asks) {
		cut(g.rep, "newest runs "+l.Of, l.Cut)
		g.runs = append(g.runs, l.Rows...)
	}
	return defined
}

func (g *reading) judgeWorkflow(w *forge.Workflow, repo string) {
	if w.State == forge.WorkflowOffInactivity {
		g.rep.Waiting = append(g.rep.Waiting, waiting{Reason: needs.WorkflowDisabled, Repo: repo, Kind: "workflow", What: w.Path})
	}
}

type line struct {
	workflow string
	repo     int64
}

// judged is the workflows with a judged run on a branch that counts.
func (g *reading) judged() map[line]bool {
	out := map[line]bool{}
	for i := range g.runs {
		run := &g.runs[i]
		if run.Trigger == forge.TriggerOther && slices.Contains(g.branches[run.RepoID], run.Branch) &&
			(run.Verdict == forge.VerdictPassing || run.Verdict == forge.VerdictFailing) {
			out[line{run.Workflow, run.RepoID}] = true
		}
	}
	return out
}

func (g *reading) judgeRuns(defined map[int64]needs.Defined) {
	paths := map[int64]string{}
	for i := range g.repos {
		paths[g.repos[i].ForgeID] = g.repos[i].Path
	}
	heads := map[int64]map[string]bool{}
	for key := range g.items {
		if it := g.items[key]; it.Kind == forge.KindPullRequest && it.Head != "" {
			if heads[it.RepoID] == nil {
				heads[it.RepoID] = map[string]bool{}
			}
			heads[it.RepoID][it.Head] = true
		}
	}
	held := needs.HeldRuns(g.runs, heads)
	for i := range held {
		r := &held[i]
		g.rep.Waiting = append(g.rep.Waiting, waiting{Reason: needs.RunWaiting, Repo: paths[r.RepoID], Kind: "run", What: r.Workflow + " @ " + r.Branch, Since: r.Started})
	}
	failing := needs.Judge(g.runs, g.branches, defined, g.now)
	for i := range failing {
		f := &failing[i]
		reason := needs.WorkflowFailing
		if f.Release {
			reason = needs.ReleaseFailing
		}
		g.rep.Waiting = append(g.rep.Waiting, waiting{Reason: reason, Repo: paths[f.Last.RepoID], Kind: "workflow", What: f.Last.Workflow + " @ " + f.Last.Branch, Since: f.Since})
	}
}

func cut(rep *report, what, reason string) {
	if reason != "" {
		rep.Cut[what] = reason
	}
}

// why is w in letters: o for the owner's, m for opened, a for assigned, r
// for a review asked for.
func why(w forge.Why) string {
	var b strings.Builder
	for i, holds := range []bool{w.Owner, w.Opened, w.Assigned, w.Review} {
		if holds {
			b.WriteByte("omar"[i])
		}
	}
	return b.String()
}
