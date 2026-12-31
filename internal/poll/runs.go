package poll

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/cplieger/forge-scout/internal/forge"
	"github.com/cplieger/forge-scout/internal/keep"
	"github.com/cplieger/forge-scout/internal/needs"
	"github.com/cplieger/forge-scout/internal/sites"
	"github.com/cplieger/go/sqlitestore"
)

const (
	// overlap is how much of what was read is read again: a site lists some
	// runs late.
	overlap = time.Hour
	// maxRunsAsked is how many runs one round asks for by their number.
	maxRunsAsked = 100
)

// Runs reads the runs each repository started since the last whole reading, then
// those by their number that can still change what waits. With days it reads at least
// all of the last [keep.FirstDays] days: an old one that was started again is in no list
// of new ones.
func (c *Connection) Runs(ctx context.Context, now time.Time, days bool, told *Told) error {
	since, err := c.Store.RunWalks(ctx, c.ID)
	if err != nil {
		return err
	}
	asks, err := c.runs(ctx, told, since, now, days)
	if err != nil {
		return err
	}
	return c.askRuns(ctx, now, told, asks)
}

func (c *Connection) runs(ctx context.Context, told *Told, since map[int64]time.Time, now time.Time, days bool) ([]sites.RunsAsk, error) {
	asks, err := c.runsWanted(ctx, since, now, days)
	if err != nil {
		return nil, err
	}
	for i, l := range c.Reader.Runs(ctx, asks) {
		if err := c.saveRuns(ctx, told, l.Asked, l.Rows, &l.Cut); err != nil {
			return nil, err
		}
		if err := c.read(ctx, told, keep.RunsOf(l.Of), l.Asked, l.Whole(), l.Cut); err != nil {
			return nil, err
		}
		// The time stands still while nothing is new, so that the site can
		// answer "unchanged".
		was, begun := since[asks[i].Repo.ForgeID]
		if from := next(asks[i].Since, l.Rows); l.Whole() && (!begun || from.After(was)) {
			if err := c.Store.SaveRunWalk(ctx, c.Site, c.ID, asks[i].Repo.ForgeID, from); err != nil {
				return nil, err
			}
		}
	}
	return asks, nil
}

// runsWanted asks each repository for its runs since the last whole reading. What is older
// than the last days is given up where it came in more than one list may hold.
func (c *Connection) runsWanted(ctx context.Context, since map[int64]time.Time, now time.Time, days bool) ([]sites.RunsAsk, error) {
	repos, err := c.Store.Repositories(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	first, err := c.Store.FirstRuns(ctx, c.Site, now)
	if err != nil {
		return nil, err
	}
	reads, err := c.Store.Reads(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	for i := range repos {
		if n := repos[i].ForgeID; since[n].Before(first) && tooMuch(reads[keep.RunsOf(repos[i].Ref)].Cut) {
			delete(since, n)
		}
	}
	return runsAsks(inAnyOrder(repos), since, first, days), nil
}

// tooMuch reports a list that was cut since it holds more than one may, and so would never
// come whole from where it began.
func tooMuch(cut string) bool { return cut == sites.TooManyRows || cut == sites.ResultWindow }

// storeFull is why a list is not whole for which the store has no room.
const storeFull = "store_full"

// saveRuns saves rows. Where the store has no room for them it sets cut, and the round
// goes on.
func (c *Connection) saveRuns(ctx context.Context, told *Told, asked time.Time, rows []forge.Run, cut *string) error {
	n, err := c.Store.SaveRuns(ctx, c.Site, asked, rows)
	told.Runs += n
	if errors.Is(err, sqlitestore.ErrFull) {
		*cut = storeFull
		return nil
	}
	return err
}

// runsAsks asks for the runs of repos since, or since first where none were read yet, and
// with days since the earlier of both.
func runsAsks(repos []forge.Repo, since map[int64]time.Time, first time.Time, days bool) []sites.RunsAsk {
	var asks []sites.RunsAsk
	for i := range repos {
		if repos[i].Unread() {
			continue
		}
		from, ok := since[repos[i].ForgeID]
		if !ok || days && from.After(first) {
			from = first
		}
		asks = append(asks, sites.RunsAsk{Repo: repos[i], Since: from})
	}
	return asks
}

// next is from when to read after a whole reading from since that brought rows.
func next(since time.Time, rows []forge.Run) time.Time {
	for i := range rows {
		if at := rows[i].Created.Add(-overlap); at.After(since) {
			since = at
		}
	}
	return since
}

// mattering are the runs that can still change what waits: those that have not
// ended, and the failed ones behind what waits, since an old run can be started
// again.
func (c *Connection) mattering(ctx context.Context, now time.Time, asks []sites.RunsAsk) ([]forge.Run, error) {
	pending, err := c.Store.PendingRuns(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	judging, err := c.Store.JudgingRuns(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	workflows, listed, err := c.Store.Workflows(ctx, c.Site)
	if err != nil {
		return nil, err
	}
	branches := map[int64][]string{}
	for i := range asks {
		branches[asks[i].Repo.ForgeID] = asks[i].Repo.Counting()
	}
	known, err := c.Store.Known(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	heads := map[string]bool{}
	for _, h := range known {
		heads[h.Item.Head] = true
	}
	out := newest(slices.DeleteFunc(pending, func(r forge.Run) bool { return r.Trigger == forge.TriggerPullRequest && !heads[r.Head] }))
	failing := needs.Judge(judging, branches, needs.DefinedBy(workflows, listed), now)
	for i := range failing {
		out = append(out, failing[i].Last)
	}
	return inAnyOrder(out), nil
}

// askRuns asks for the runs that matter and that the lists from asks no longer
// hold.
func (c *Connection) askRuns(ctx context.Context, now time.Time, told *Told, asks []sites.RunsAsk) error {
	wanted, err := c.mattering(ctx, now, asks)
	if err != nil {
		return err
	}
	from := map[int64]*sites.RunsAsk{}
	for i := range asks {
		from[asks[i].Repo.ForgeID] = &asks[i]
	}
	var out []sites.RunAsk
	for i := range wanted {
		r := &wanted[i]
		a := from[r.RepoID]
		if a == nil || !r.Created.Before(a.Since) || len(out) == maxRunsAsked || slices.ContainsFunc(out, func(o sites.RunAsk) bool { return o.ID == r.ID && o.Repo.ForgeID == r.RepoID }) {
			continue
		}
		out = append(out, sites.RunAsk{Repo: a.Repo, ID: r.ID})
	}
	return c.saveAsked(ctx, told, c.Reader.AskRuns(ctx, out))
}

func (c *Connection) saveAsked(ctx context.Context, told *Told, answers []sites.RunAnswer) (err error) {
	told.RunsAsked += len(answers)
	for i := range answers {
		a := &answers[i]
		switch {
		case a.Gone:
			err = c.Store.DropRun(ctx, c.Site, a.Ask.Repo.ForgeID, a.Ask.ID)
		case a.Reason == "":
			err = c.saveRuns(ctx, told, a.Asked, []forge.Run{a.Run}, new(string)) // the store has it, so a full one takes it
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// newest is the newest run of each workflow and branch, and of a pull request's
// of each commit, since two forks can name their branch alike: a newer one
// overtakes the others, so nobody has to know how those ended.
func newest(runs []forge.Run) []forge.Run {
	type line struct {
		workflow, branch, commit string
		repo                     int64
	}
	last := map[line]*forge.Run{}
	for i := range runs {
		k := line{workflow: runs[i].Workflow, branch: runs[i].Branch, repo: runs[i].RepoID}
		if runs[i].Trigger == forge.TriggerPullRequest {
			k.commit = runs[i].Head
		}
		if was := last[k]; was == nil || was.ID < runs[i].ID {
			last[k] = &runs[i]
		}
	}
	out := make([]forge.Run, 0, len(last))
	for _, r := range last {
		out = append(out, *r)
	}
	return out
}
